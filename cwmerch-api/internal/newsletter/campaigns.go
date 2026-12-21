package newsletter

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/woo"
)

// Campaign is one email sent to one or more lists.
type Campaign struct {
	ID uint64 `json:"id"`
	// Name is the back office's (the recipients see Subject).
	Name    string `json:"name"`
	Subject string `json:"subject"`
	// Preheader is the line mail clients show after the subject.
	Preheader string `json:"preheader"`
	// Heading is the title of the email's header ("" = the subject).
	Heading string `json:"heading"`
	// Body is the HTML content; {first_name}, {last_name}, {email},
	// {site_title}, {site_url} and {unsubscribe_url} are filled per recipient.
	Body  string   `json:"body"`
	Lists []uint64 `json:"lists"`
	// Status: draft, scheduled, sending, paused, sent or cancelled.
	Status      string     `json:"status"`
	ScheduledAt *time.Time `json:"scheduledAt"`
	StartedAt   *time.Time `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	Stats       Stats      `json:"stats"`
	// Attachments are the files every email carries (attachments.go).
	Attachments []Attachment `json:"attachments"`
}

// Stats counts a campaign's recipients by state.
type Stats struct {
	Recipients int64 `json:"recipients"`
	Pending    int64 `json:"pending"`
	Sent       int64 `json:"sent"`
	Failed     int64 `json:"failed"`
	Skipped    int64 `json:"skipped"`
	// EtaMinutes estimates the time left to send the pending ones at the
	// settings' rate (sending campaigns only).
	EtaMinutes int64 `json:"etaMinutes,omitempty"`
}

// CampaignInput is what the back office sends.
type CampaignInput struct {
	Name      string   `json:"name"`
	Subject   string   `json:"subject"`
	Preheader string   `json:"preheader"`
	Heading   string   `json:"heading"`
	Body      string   `json:"body"`
	Lists     []uint64 `json:"lists"`
}

// MaxBody caps a campaign's HTML.
const MaxBody = 2 << 20

const campaignCols = `id, name, subject, preheader, heading, body, lists, status, scheduled_at, started_at, finished_at, created_at, updated_at`

func nullTime(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func (s *Service) scanCampaigns(ctx context.Context, where string, args ...any) ([]Campaign, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT `+campaignCols+` FROM `+s.t("cwmerch_mail_campaigns")+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []Campaign{}
	for rows.Next() {
		var c Campaign
		var lists []byte
		var sched, started, finished sql.NullTime
		if err := rows.Scan(&c.ID, &c.Name, &c.Subject, &c.Preheader, &c.Heading, &c.Body, &lists, &c.Status, &sched, &started, &finished, &c.CreatedAt, &c.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(lists, &c.Lists)
		if c.Lists == nil {
			c.Lists = []uint64{}
		}
		c.ScheduledAt, c.StartedAt, c.FinishedAt = nullTime(sched), nullTime(started), nullTime(finished)
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.fillAttachments(ctx, out); err != nil {
		return nil, err
	}
	return out, s.fillStats(ctx, out)
}

func (s *Service) fillStats(ctx context.Context, cs []Campaign) error {
	if len(cs) == 0 {
		return nil
	}
	ids, at := make([]any, len(cs)), map[uint64]int{}
	for i, c := range cs {
		ids[i], at[c.ID] = c.ID, i
	}
	rows, err := s.db().QueryContext(ctx, `SELECT campaign_id, status, COUNT(*) FROM `+s.t("cwmerch_mail_queue")+
		` WHERE campaign_id IN (`+placeholders(len(ids))+`) GROUP BY campaign_id, status`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uint64
		var status string
		var n int64
		if err := rows.Scan(&id, &status, &n); err != nil {
			return err
		}
		st := &cs[at[id]].Stats
		st.Recipients += n
		switch status {
		case QueuePending:
			st.Pending = n
		case QueueSent:
			st.Sent = n
		case QueueFailed:
			st.Failed = n
		case QueueSkipped:
			st.Skipped = n
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	settings := s.Settings(ctx)
	for i := range cs {
		if st := &cs[i].Stats; cs[i].Status == CampaignSending && st.Pending > 0 {
			st.EtaMinutes = settings.Minutes(int(st.Pending))
		}
	}
	return nil
}

// Campaigns lists them, newest first (status "" = all), without their body
// (read one for it).
func (s *Service) Campaigns(ctx context.Context, status, search string, page, perPage int) (woo.Paged[Campaign], error) {
	page, perPage, offset := woo.Page(page, perPage)
	where, args := "1 = 1", []any{}
	if status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}
	for _, w := range strings.Fields(strings.ToLower(search)) {
		like := "%" + likeEscape(w) + "%"
		where += " AND (LOWER(name) LIKE ? OR LOWER(subject) LIKE ?)"
		args = append(args, like, like)
	}
	var total int64
	if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.t("cwmerch_mail_campaigns")+` WHERE `+where, args...).Scan(&total); err != nil {
		return woo.Paged[Campaign]{}, err
	}
	items, err := s.scanCampaigns(ctx, where+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, perPage, offset)...)
	if err != nil {
		return woo.Paged[Campaign]{}, err
	}
	for i := range items {
		items[i].Body = ""
	}
	return woo.NewPaged(items, total, page, perPage), nil
}

// Campaign is one campaign with its counts.
func (s *Service) Campaign(ctx context.Context, id uint64) (Campaign, error) {
	cs, err := s.scanCampaigns(ctx, "id = ?", id)
	if err != nil {
		return Campaign{}, err
	}
	if len(cs) == 0 {
		return Campaign{}, woo.ErrNotFound
	}
	return cs[0], nil
}

// SaveCampaign creates (id 0) or edits a campaign that has not started
// (draft, scheduled or paused before its start).
func (s *Service) SaveCampaign(ctx context.Context, id uint64, in CampaignInput, by uint64) (Campaign, error) {
	if len(in.Body) > MaxBody {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.textTooLong", "The email is too long")
	}
	lists, err := s.existingLists(ctx, in.Lists, false)
	if err != nil {
		return Campaign{}, err
	}
	raw, _ := json.Marshal(lists)
	name, subject := cut(in.Name, 190), cut(in.Subject, 255)
	if name == "" {
		name = subject
	}
	table := s.t("cwmerch_mail_campaigns")
	args := []any{name, subject, cut(in.Preheader, 255), cut(in.Heading, 255), in.Body, string(raw), nullIfZero(by)}
	if id == 0 {
		res, err := s.db().ExecContext(ctx, `INSERT INTO `+table+` (name, subject, preheader, heading, body, lists, created_by, updated_by, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'draft')`,
			append(args, nullIfZero(by))...)
		if err != nil {
			return Campaign{}, err
		}
		n, _ := res.LastInsertId()
		return s.Campaign(ctx, uint64(n))
	}
	cur, err := s.Campaign(ctx, id)
	if err != nil {
		return Campaign{}, err
	}
	if !editable(cur) {
		return Campaign{}, refuse(http.StatusConflict, "errors.campaignStarted", "A campaign can't be changed once it has started: duplicate it")
	}
	if _, err := s.db().ExecContext(ctx, `UPDATE `+table+` SET name = ?, subject = ?, preheader = ?, heading = ?, body = ?, lists = ?, updated_by = ? WHERE id = ?`,
		append(args, id)...); err != nil {
		return Campaign{}, err
	}
	return s.Campaign(ctx, id)
}

func editable(c Campaign) bool {
	switch c.Status {
	case CampaignDraft, CampaignScheduled:
		return true
	case CampaignPaused:
		return c.StartedAt == nil
	}
	return false
}

// DeleteCampaign removes a campaign that isn't sending (pause it first).
func (s *Service) DeleteCampaign(ctx context.Context, id uint64) error {
	c, err := s.Campaign(ctx, id)
	if err != nil {
		return err
	}
	if c.Status == CampaignSending {
		return refuse(http.StatusConflict, "errors.campaignSending", "Pause or cancel the campaign before deleting it")
	}
	_, err = s.db().ExecContext(ctx, `DELETE FROM `+s.t("cwmerch_mail_campaigns")+` WHERE id = ?`, id)
	return err
}

// DuplicateCampaign copies a campaign as a new draft.
func (s *Service) DuplicateCampaign(ctx context.Context, id uint64, by uint64) (Campaign, error) {
	c, err := s.Campaign(ctx, id)
	if err != nil {
		return Campaign{}, err
	}
	suffix := map[string]string{"fr": " (copie)", "ar": " (نسخة)"}[s.woo.Lang(ctx)]
	if suffix == "" {
		suffix = " (copy)"
	}
	copied, err := s.SaveCampaign(ctx, 0, CampaignInput{Name: cut(c.Name, 180) + suffix, Subject: c.Subject, Preheader: c.Preheader,
		Heading: c.Heading, Body: c.Body, Lists: c.Lists}, by)
	if err != nil || len(c.Attachments) == 0 {
		return copied, err
	}
	if err := s.copyAttachments(ctx, id, copied.ID, by); err != nil {
		// no copy without its files: it would be sent incomplete
		_ = s.DeleteCampaign(ctx, copied.ID)
		return Campaign{}, err
	}
	return s.Campaign(ctx, copied.ID)
}

// Schedule starts a campaign: at once (at nil or past) or at a given time.
// The job then queues its recipients and sends them, spaced out.
func (s *Service) Schedule(ctx context.Context, id uint64, at *time.Time, by uint64) (Campaign, error) {
	c, err := s.Campaign(ctx, id)
	if err != nil {
		return Campaign{}, err
	}
	if c.Status != CampaignDraft && c.Status != CampaignScheduled {
		return Campaign{}, refuse(http.StatusConflict, "errors.campaignStarted", "This campaign has already started")
	}
	if s.mailer.Sender().Transport(ctx) == "" {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.noEmailTransport", "No email transport is configured (Settings > Emails)")
	}
	if strings.TrimSpace(c.Subject) == "" || strings.TrimSpace(stripTags(c.Body)) == "" {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.campaignIncomplete", "The campaign needs a subject and a content")
	}
	if len(c.Lists) == 0 {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.campaignNoList", "Choose at least one list")
	}
	when := time.Now().UTC()
	if at != nil && at.After(when) {
		when = at.UTC()
	}
	if _, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_campaigns")+` SET status = 'scheduled', scheduled_at = ?, updated_by = ? WHERE id = ?`,
		when, nullIfZero(by), id); err != nil {
		return Campaign{}, err
	}
	s.Wake()
	return s.Campaign(ctx, id)
}

// Unschedule brings a scheduled campaign back to a draft.
func (s *Service) Unschedule(ctx context.Context, id uint64) (Campaign, error) {
	return s.transition(ctx, id, []string{CampaignScheduled}, CampaignDraft, "scheduled_at = NULL")
}

// Pause stops sending (the queued emails wait); Resume goes on.
func (s *Service) Pause(ctx context.Context, id uint64) (Campaign, error) {
	return s.transition(ctx, id, []string{CampaignSending, CampaignScheduled}, CampaignPaused, "")
}

// Resume goes on with a paused campaign (from its start when it had not
// started yet).
func (s *Service) Resume(ctx context.Context, id uint64) (Campaign, error) {
	c, err := s.Campaign(ctx, id)
	if err != nil {
		return Campaign{}, err
	}
	if c.Status != CampaignPaused {
		return Campaign{}, refuse(http.StatusConflict, "errors.campaignNotPaused", "This campaign is not paused")
	}
	if c.StartedAt == nil {
		return s.Schedule(ctx, id, c.ScheduledAt, 0)
	}
	c, err = s.transition(ctx, id, []string{CampaignPaused}, CampaignSending, "")
	s.Wake()
	return c, err
}

// Cancel stops a campaign for good: the emails not sent yet are dropped.
func (s *Service) Cancel(ctx context.Context, id uint64) (Campaign, error) {
	c, err := s.transition(ctx, id, []string{CampaignSending, CampaignScheduled, CampaignPaused}, CampaignCancelled, "finished_at = ?", time.Now().UTC())
	if err != nil {
		return c, err
	}
	if _, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_queue")+` SET status = 'skipped', error = 'cancelled' WHERE campaign_id = ? AND status = 'pending'`, id); err != nil {
		return c, err
	}
	return s.Campaign(ctx, id)
}

func (s *Service) transition(ctx context.Context, id uint64, from []string, to, set string, setArgs ...any) (Campaign, error) {
	q := `UPDATE ` + s.t("cwmerch_mail_campaigns") + ` SET status = ?`
	args := []any{to}
	if set != "" {
		q += ", " + set
		args = append(args, setArgs...)
	}
	q += ` WHERE id = ? AND status IN (` + placeholders(len(from)) + `)`
	args = append(args, id)
	for _, f := range from {
		args = append(args, f)
	}
	res, err := s.db().ExecContext(ctx, q, args...)
	if err != nil {
		return Campaign{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Campaign(ctx, id); err != nil {
			return Campaign{}, err
		}
		return Campaign{}, refuse(http.StatusConflict, "errors.campaignStatus", "Not possible in the campaign's current state")
	}
	return s.Campaign(ctx, id)
}

// Recipient is a queued email of a campaign.
type Recipient struct {
	ID          uint64     `json:"id"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	Attempts    int        `json:"attempts"`
	AttemptedAt *time.Time `json:"attemptedAt"`
	Error       string     `json:"error"`
}

// Recipients lists a campaign's queued emails (status "" = all).
func (s *Service) Recipients(ctx context.Context, id uint64, status string, page, perPage int) (woo.Paged[Recipient], error) {
	page, perPage, offset := woo.Page(page, perPage)
	where, args := "campaign_id = ?", []any{id}
	if status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}
	table := s.t("cwmerch_mail_queue")
	var total int64
	if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE `+where, args...).Scan(&total); err != nil {
		return woo.Paged[Recipient]{}, err
	}
	rows, err := s.db().QueryContext(ctx, `SELECT id, email, status, attempts, attempted_at, error FROM `+table+` WHERE `+where+
		` ORDER BY id LIMIT ? OFFSET ?`, append(args, perPage, offset)...)
	if err != nil {
		return woo.Paged[Recipient]{}, err
	}
	defer rows.Close()
	items := []Recipient{}
	for rows.Next() {
		var r Recipient
		var at sql.NullTime
		if err := rows.Scan(&r.ID, &r.Email, &r.Status, &r.Attempts, &at, &r.Error); err != nil {
			return woo.Paged[Recipient]{}, err
		}
		r.AttemptedAt = nullTime(at)
		items = append(items, r)
	}
	return woo.NewPaged(items, total, page, perPage), rows.Err()
}

// RetryFailed queues a campaign's failed emails again (a sent or sending
// campaign goes back to sending).
func (s *Service) RetryFailed(ctx context.Context, id uint64) (Campaign, error) {
	c, err := s.Campaign(ctx, id)
	if err != nil {
		return Campaign{}, err
	}
	if c.Status != CampaignSent && c.Status != CampaignSending && c.Status != CampaignPaused {
		return Campaign{}, refuse(http.StatusConflict, "errors.campaignStatus", "Not possible in the campaign's current state")
	}
	if _, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_queue")+` SET status = 'pending', attempts = 0, next_at = NULL, error = '' WHERE campaign_id = ? AND status = 'failed'`, id); err != nil {
		return Campaign{}, err
	}
	if c.Status == CampaignSent {
		if _, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_campaigns")+` SET status = 'sending', finished_at = NULL WHERE id = ?`, id); err != nil {
			return Campaign{}, err
		}
	}
	s.Wake()
	return s.Campaign(ctx, id)
}

// Audience counts the subscribed addresses of lists (each once): the
// recipients a campaign to them would have now.
func (s *Service) Audience(ctx context.Context, lists []uint64) (int64, error) {
	ids, err := s.existingLists(ctx, lists, false)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	args := []any{}
	for _, id := range ids {
		args = append(args, id)
	}
	var n int64
	err = s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.t("cwmerch_mail_subscribers")+` su WHERE su.status = 'subscribed' AND EXISTS (SELECT 1 FROM `+
		s.t("cwmerch_mail_list_members")+` m WHERE m.subscriber_id = su.id AND m.list_id IN (`+placeholders(len(ids))+`))`, args...).Scan(&n)
	return n, err
}

func listLiteral(ids []uint64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatUint(id, 10)
	}
	return strings.Join(parts, ", ")
}

// enqueue queues a starting campaign's recipients (the subscribed members
// of its lists, each once).
func (s *Service) enqueue(ctx context.Context, c Campaign) (int64, error) {
	ids, err := s.existingLists(ctx, c.Lists, false)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	res, err := s.db().ExecContext(ctx, fmt.Sprintf(`INSERT IGNORE INTO %s (campaign_id, subscriber_id, email, status)
		SELECT %d, su.id, su.email, 'pending' FROM %s su WHERE su.status = 'subscribed' AND EXISTS (SELECT 1 FROM %s m WHERE m.subscriber_id = su.id AND m.list_id IN (%s))`,
		s.t("cwmerch_mail_queue"), c.ID, s.t("cwmerch_mail_subscribers"), s.t("cwmerch_mail_list_members"), listLiteral(ids)))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
