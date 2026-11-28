package searchreplace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"cwmerch-api/internal/db"
)

// The tables cwmerch works on (suffixes after the prefix): WordPress' own, plus
// every woocommerce_*, wc_* and cwmerch_* table.
var coreTables = map[string]bool{
	"posts": true, "postmeta": true, "options": true, "terms": true, "term_taxonomy": true, "term_relationships": true,
	"termmeta": true, "users": true, "usermeta": true, "comments": true, "commentmeta": true,
}

func usedTable(suffix string) bool {
	return coreTables[suffix] || strings.HasPrefix(suffix, "woocommerce_") || strings.HasPrefix(suffix, "wc_") || strings.HasPrefix(suffix, "cwmerch_")
}

// Table is one table the screen offers.
type Table struct {
	Name string `json:"name"` // without the prefix
	Full string `json:"table"`
	Rows int64  `json:"rows"` // estimate
}

// Options is a run.
type Options struct {
	Search          string   `json:"search"`
	Replace         string   `json:"replace"`
	Tables          []string `json:"tables"`
	CaseInsensitive bool     `json:"caseInsensitive"`
	// ReplaceGUIDs also rewrites posts.guid (WordPress advises against it on
	// a live site: feed readers use it as the post's identity).
	ReplaceGUIDs bool `json:"replaceGuids"`
	// DryRun only reports what would change.
	DryRun    bool `json:"dryRun"`
	BatchSize int  `json:"batchSize"`
}

// Change is one rewritten cell, for the report.
type Change struct {
	Key    string `json:"key"`
	Column string `json:"column"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// TableReport is a table's result.
type TableReport struct {
	Table        string   `json:"table"`
	Rows         int64    `json:"rows"`
	Scanned      int64    `json:"scanned"`
	ChangedRows  int64    `json:"changedRows"`
	ChangedCells int64    `json:"changedCells"`
	Occurrences  int64    `json:"occurrences"`
	Unsafe       int64    `json:"unsafe"` // unparseable serialized values left alone
	Status       string   `json:"status"` // pending | running | done | skipped | failed
	Reason       string   `json:"reason,omitempty"`
	Samples      []Change `json:"samples"`
	DurationMsec int64    `json:"durationMs"`
}

// Job is a run (one at a time).
type Job struct {
	ID              string        `json:"id"`
	Search          string        `json:"search"`
	Replace         string        `json:"replace"`
	CaseInsensitive bool          `json:"caseInsensitive"`
	ReplaceGUIDs    bool          `json:"replaceGuids"`
	DryRun          bool          `json:"dryRun"`
	Status          string        `json:"status"` // running | done | failed
	Tables          []TableReport `json:"tables"`
	ChangedRows     int64         `json:"changedRows"`
	ChangedCells    int64         `json:"changedCells"`
	Occurrences     int64         `json:"occurrences"`
	Error           string        `json:"error,omitempty"`
	StartedAt       time.Time     `json:"startedAt"`
	FinishedAt      *time.Time    `json:"finishedAt,omitempty"`
	StartedBy       uint64        `json:"startedBy"`
}

const maxSamples = 20

var (
	ErrRunning  = errors.New("a search and replace is already running")
	ErrNoSearch = errors.New("nothing to search")
	ErrSame     = errors.New("the replacement is the searched string")
	ErrNoTable  = errors.New("no table selected")
)

// Service runs the search and replace on the main database.
type Service struct {
	main *db.DB
	// OnDone runs after a real (not dry) run changed something.
	OnDone func(j Job)

	mu  sync.Mutex
	job *Job
}

func New(main *db.DB) *Service { return &Service{main: main} }

type conn struct {
	db     *sql.DB
	pg     bool
	prefix string
}

func (c *conn) quote(id string) string {
	if c.pg {
		return `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
	}
	return "`" + strings.ReplaceAll(id, "`", "``") + "`"
}

func (c *conn) ph(n int) string {
	if c.pg {
		return "$" + strconv.Itoa(n)
	}
	return "?"
}

func (s *Service) open(ctx context.Context) (*conn, error) {
	raw, err := db.OpenRaw(ctx, s.main.Config)
	if err != nil {
		return nil, err
	}
	return &conn{db: raw, pg: s.main.Type == db.Postgres, prefix: s.main.Config.Prefix}, nil
}

// Tables lists the tables cwmerch works on, with a row estimate.
func (s *Service) Tables(ctx context.Context) ([]Table, error) {
	c, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	defer c.db.Close()
	return c.tables(ctx)
}

func (c *conn) tables(ctx context.Context) ([]Table, error) {
	q := `SELECT table_name, COALESCE(table_rows, 0) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'`
	if c.pg {
		q = `SELECT t.table_name::text, GREATEST(COALESCE(cl.reltuples, 0), 0)::bigint FROM information_schema.tables t
			LEFT JOIN pg_class cl ON cl.relname = t.table_name AND cl.relnamespace = to_regnamespace(current_schema())
			WHERE t.table_schema = current_schema() AND t.table_type = 'BASE TABLE'`
	}
	rows, err := c.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Table{}
	for rows.Next() {
		var name string
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(c.prefix)) {
			continue
		}
		suffix := strings.ToLower(name[len(c.prefix):])
		if usedTable(suffix) {
			out = append(out, Table{Name: suffix, Full: name, Rows: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, rows.Err()
}

type column struct {
	name string
	json bool // json / jsonb (PostgreSQL needs a cast on write)
}

// textColumns are the columns a string can live in.
func (c *conn) textColumns(ctx context.Context, table string) ([]column, error) {
	q := `SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? ORDER BY ordinal_position`
	if c.pg {
		// udt_name: WordPress' tables use citext (case-insensitive text) on PostgreSQL.
		q = `SELECT column_name::text, CASE WHEN data_type = 'USER-DEFINED' THEN udt_name::text ELSE data_type::text END
			FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 ORDER BY ordinal_position`
	}
	rows, err := c.db.QueryContext(ctx, q, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var n, t string
		if err := rows.Scan(&n, &t); err != nil {
			return nil, err
		}
		t = strings.ToLower(t)
		switch {
		case t == "json" || t == "jsonb":
			out = append(out, column{name: n, json: true})
		case strings.Contains(t, "char") || strings.Contains(t, "text"): // incl. citext
			out = append(out, column{name: n})
		}
	}
	return out, rows.Err()
}

// primaryKey is the table's primary key columns (in order).
func (c *conn) primaryKey(ctx context.Context, table string) ([]string, error) {
	q := `SELECT column_name FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = ? AND index_name = 'PRIMARY' ORDER BY seq_in_index`
	arg := table
	if c.pg {
		q = `SELECT a.attname::text FROM pg_index i JOIN unnest(i.indkey) WITH ORDINALITY AS k(attnum, n) ON true
			JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum
			WHERE i.indrelid = to_regclass($1) AND i.indisprimary ORDER BY k.n`
		arg = `"` + table + `"`
	}
	rows, err := c.db.QueryContext(ctx, q, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Current is the running or last job (nil before the first one).
func (s *Service) Current() *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job == nil {
		return nil
	}
	j := *s.job
	j.Tables = append([]TableReport(nil), s.job.Tables...)
	return &j
}

func (s *Service) update(fn func(j *Job)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s.job)
}

// Start checks the options and runs the job in the background.
func (s *Service) Start(ctx context.Context, o Options, by uint64) (*Job, error) {
	if o.Search == "" {
		return nil, ErrNoSearch
	}
	if o.Search == o.Replace && !o.CaseInsensitive {
		return nil, ErrSame
	}
	if o.BatchSize <= 0 {
		o.BatchSize = 1000
	}
	if o.BatchSize > 20000 {
		o.BatchSize = 20000
	}
	s.mu.Lock()
	if s.job != nil && s.job.Status == "running" {
		s.mu.Unlock()
		return nil, ErrRunning
	}
	s.mu.Unlock()

	c, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	all, err := c.tables(ctx)
	if err != nil {
		_ = c.db.Close()
		return nil, err
	}
	byName := map[string]Table{}
	for _, t := range all {
		byName[t.Name] = t
	}
	var chosen []Table
	seen := map[string]bool{}
	for _, name := range o.Tables {
		name = strings.ToLower(strings.TrimSpace(name))
		name = strings.TrimPrefix(name, strings.ToLower(c.prefix))
		if t, ok := byName[name]; ok && !seen[name] {
			chosen = append(chosen, t)
			seen[name] = true
		}
	}
	if len(chosen) == 0 {
		_ = c.db.Close()
		return nil, ErrNoTable
	}
	job := &Job{ID: uuid.NewString(), Search: o.Search, Replace: o.Replace, CaseInsensitive: o.CaseInsensitive,
		ReplaceGUIDs: o.ReplaceGUIDs, DryRun: o.DryRun, Status: "running", StartedAt: time.Now().UTC(), StartedBy: by}
	for _, t := range chosen {
		job.Tables = append(job.Tables, TableReport{Table: t.Name, Rows: t.Rows, Status: "pending", Samples: []Change{}})
	}
	s.mu.Lock()
	if s.job != nil && s.job.Status == "running" {
		s.mu.Unlock()
		_ = c.db.Close()
		return nil, ErrRunning
	}
	s.job = job
	s.mu.Unlock()

	go s.run(c, chosen, o)
	return s.Current(), nil
}

func (s *Service) run(c *conn, tables []Table, o Options) {
	defer c.db.Close()
	ctx := context.Background()
	var failure error
	for i, t := range tables {
		s.update(func(j *Job) { j.Tables[i].Status = "running" })
		started := time.Now()
		rep, err := s.table(ctx, c, t, o, func(r TableReport) {
			s.update(func(j *Job) {
				r.Status, r.Rows = "running", j.Tables[i].Rows
				j.Tables[i] = r
			})
		})
		rep.DurationMsec = time.Since(started).Milliseconds()
		if err != nil {
			rep.Status, rep.Reason = "failed", err.Error()
			failure = fmt.Errorf("%s: %w", t.Name, err)
			slog.Error("search and replace failed", "table", t.Full, "error", err)
		}
		s.update(func(j *Job) {
			if rep.Rows == 0 {
				rep.Rows = j.Tables[i].Rows
			}
			j.Tables[i] = rep
			j.ChangedRows += rep.ChangedRows
			j.ChangedCells += rep.ChangedCells
			j.Occurrences += rep.Occurrences
		})
		if failure != nil {
			break
		}
	}
	now := time.Now().UTC()
	s.update(func(j *Job) {
		j.FinishedAt = &now
		j.Status = "done"
		if failure != nil {
			j.Status, j.Error = "failed", failure.Error()
			for k := range j.Tables {
				if j.Tables[k].Status == "pending" {
					j.Tables[k].Status = "skipped"
				}
			}
		}
	})
	if done := s.Current(); done != nil && !done.DryRun && done.ChangedCells > 0 && s.OnDone != nil {
		s.OnDone(*done)
	}
}

// table scans one table by primary key order (keyset pagination: rewriting a
// row never moves the cursor) and rewrites (or counts, dry run) its cells.
func (s *Service) table(ctx context.Context, c *conn, t Table, o Options, progress func(TableReport)) (TableReport, error) {
	rep := TableReport{Table: t.Name, Rows: t.Rows, Status: "done", Samples: []Change{}}
	pk, err := c.primaryKey(ctx, t.Full)
	if err != nil {
		return rep, err
	}
	if len(pk) == 0 {
		rep.Status, rep.Reason = "skipped", "no primary key"
		return rep, nil
	}
	cols, err := c.textColumns(ctx, t.Full)
	if err != nil {
		return rep, err
	}
	isPK := map[string]bool{}
	for _, k := range pk {
		isPK[strings.ToLower(k)] = true
	}
	var targets []column
	for _, col := range cols {
		lower := strings.ToLower(col.name)
		// Keys are never rewritten (they hold the scan's position), nor the
		// post GUIDs unless asked.
		if isPK[lower] || (t.Name == "posts" && lower == "guid" && !o.ReplaceGUIDs) {
			continue
		}
		targets = append(targets, col)
	}
	if len(targets) == 0 {
		rep.Status, rep.Reason = "skipped", "no text column"
		return rep, nil
	}
	if err := c.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+c.quote(t.Full)).Scan(&rep.Rows); err != nil {
		return rep, err
	}

	selCols := make([]string, 0, len(pk)+len(targets))
	for _, k := range pk {
		selCols = append(selCols, c.quote(k))
	}
	for _, col := range targets {
		if col.json && c.pg {
			selCols = append(selCols, "CAST("+c.quote(col.name)+" AS TEXT)")
		} else if col.json {
			selCols = append(selCols, "CAST("+c.quote(col.name)+" AS CHAR)")
		} else {
			selCols = append(selCols, c.quote(col.name))
		}
	}
	quotedPK := make([]string, len(pk))
	for i, k := range pk {
		quotedPK[i] = c.quote(k)
	}
	order := strings.Join(quotedPK, ", ")

	r := NewReplacer(o.Search, o.Replace, o.CaseInsensitive)
	var last []any
	for {
		q := `SELECT ` + strings.Join(selCols, ", ") + ` FROM ` + c.quote(t.Full)
		args := []any{}
		if last != nil {
			phs := make([]string, len(last))
			for i := range last {
				phs[i] = c.ph(i + 1)
			}
			if len(pk) == 1 {
				q += ` WHERE ` + quotedPK[0] + ` > ` + phs[0]
			} else {
				q += ` WHERE (` + order + `) > (` + strings.Join(phs, ", ") + `)`
			}
			args = append(args, last...)
		}
		q += ` ORDER BY ` + order + ` LIMIT ` + strconv.Itoa(o.BatchSize)
		batch, err := c.read(ctx, q, args, len(pk), len(targets))
		if err != nil {
			return rep, err
		}
		if len(batch) == 0 {
			break
		}
		type update struct {
			key  []any
			sets map[int]string
		}
		var updates []update
		for _, row := range batch {
			rep.Scanned++
			sets := map[int]string{}
			for i, v := range row.values {
				if !v.Valid || v.String == "" {
					continue
				}
				before := r.Count
				out := r.Value(v.String)
				if out == v.String || r.Count == before {
					continue
				}
				sets[i] = out
				rep.ChangedCells++
				if len(rep.Samples) < maxSamples {
					rep.Samples = append(rep.Samples, Change{Key: keyLabel(pk, row.key), Column: targets[i].name,
						Before: Excerpt(v.String, o.Search, o.CaseInsensitive, 60), After: Excerpt(out, o.Replace, false, 60)})
				}
			}
			if len(sets) > 0 {
				rep.ChangedRows++
				updates = append(updates, update{key: row.key, sets: sets})
			}
		}
		if !o.DryRun && len(updates) > 0 {
			tx, err := c.db.BeginTx(ctx, nil)
			if err != nil {
				return rep, err
			}
			for _, u := range updates {
				idx := make([]int, 0, len(u.sets))
				for i := range u.sets {
					idx = append(idx, i)
				}
				sort.Ints(idx)
				parts := []string{}
				args := []any{}
				for _, i := range idx {
					ph := c.ph(len(args) + 1)
					if targets[i].json && c.pg {
						ph = "CAST(" + ph + " AS " + "jsonb)"
					}
					parts = append(parts, c.quote(targets[i].name)+" = "+ph)
					args = append(args, u.sets[i])
				}
				where := []string{}
				for k, col := range quotedPK {
					where = append(where, col+" = "+c.ph(len(args)+1))
					args = append(args, u.key[k])
				}
				if _, err := tx.ExecContext(ctx, `UPDATE `+c.quote(t.Full)+` SET `+strings.Join(parts, ", ")+` WHERE `+strings.Join(where, " AND "), args...); err != nil {
					_ = tx.Rollback()
					return rep, err
				}
			}
			if err := tx.Commit(); err != nil {
				return rep, err
			}
		}
		rep.Occurrences, rep.Unsafe = r.Count, r.Unsafe
		progress(rep)
		last = batch[len(batch)-1].key
		if len(batch) < o.BatchSize {
			break
		}
	}
	rep.Occurrences, rep.Unsafe = r.Count, r.Unsafe
	return rep, nil
}

type scanned struct {
	key    []any
	values []sql.NullString
}

func (c *conn) read(ctx context.Context, q string, args []any, nKeys, nValues int) ([]scanned, error) {
	rows, err := c.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []scanned
	for rows.Next() {
		row := scanned{key: make([]any, nKeys), values: make([]sql.NullString, nValues)}
		dest := make([]any, 0, nKeys+nValues)
		for i := range row.key {
			dest = append(dest, &row.key[i])
		}
		for i := range row.values {
			dest = append(dest, &row.values[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, k := range row.key {
			if b, ok := k.([]byte); ok {
				row.key[i] = string(b)
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func keyLabel(pk []string, key []any) string {
	parts := make([]string, len(pk))
	for i, k := range pk {
		parts[i] = fmt.Sprintf("%s=%v", k, key[i])
	}
	return strings.Join(parts, ", ")
}
