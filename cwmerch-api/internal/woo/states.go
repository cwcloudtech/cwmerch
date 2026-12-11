package woo

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The states of the countries live in the decision table cwmerch_states
// (seeded by migration V15, enriched by later migrations or the back office:
// Settings > Regions). They are loaded in memory and reloaded every few
// minutes, so that the package functions (CountryByCode, CountryStateName...)
// need no database.

type statesSnapshot struct {
	byCountry map[string][]State
	at        time.Time
}

var (
	statesCache  atomic.Pointer[statesSnapshot]
	statesLoadMu sync.Mutex
)

const statesTTL = 5 * time.Minute

// noStateCountries: WooCommerce hides the state field for these countries
// (i18n/states.php lists them with no state).
var noStateCountries = map[string]bool{"AF": true, "AT": true, "AX": true, "BE": true, "BH": true, "BI": true, "CZ": true, "DK": true,
	"EE": true, "ET": true, "FI": true, "GF": true, "GP": true, "IL": true, "IM": true, "IS": true, "KR": true, "KW": true, "LB": true,
	"LI": true, "LK": true, "LU": true, "MF": true, "MQ": true, "MT": true, "NL": true, "NO": true, "PL": true, "PR": true, "PT": true,
	"RE": true, "RS": true, "RW": true, "SE": true, "SG": true, "SI": true, "SK": true, "VN": true, "YT": true}

// statesOf are a country's states ([] when none or not loaded yet).
func statesOf(country string) []State {
	if snap := statesCache.Load(); snap != nil {
		return snap.byCountry[strings.ToUpper(country)]
	}
	return nil
}

// withStates fills a country with its states.
func withStates(c Country) Country {
	if st := statesOf(c.Code); len(st) > 0 {
		c.States = st
	} else {
		c.States = []State{}
		c.HideState = noStateCountries[c.Code]
	}
	return c
}

// EnsureStates (re)loads the states table when it is older than a few
// minutes. A failure keeps the previous copy.
func (s *Store) EnsureStates(ctx context.Context) {
	if snap := statesCache.Load(); snap != nil && time.Since(snap.at) < statesTTL {
		return
	}
	statesLoadMu.Lock()
	defer statesLoadMu.Unlock()
	if snap := statesCache.Load(); snap != nil && time.Since(snap.at) < statesTTL {
		return
	}
	_ = s.reloadStates(ctx)
}

func (s *Store) reloadStates(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT country, code, name, region, postcodes FROM `+s.T("cwmerch_states")+` ORDER BY country, position, code`)
	if err != nil {
		if prev := statesCache.Load(); prev != nil {
			statesCache.Store(&statesSnapshot{byCountry: prev.byCountry, at: time.Now()})
		}
		return err
	}
	defer rows.Close()
	by := map[string][]State{}
	for rows.Next() {
		var country, postcodes string
		var st State
		if err := rows.Scan(&country, &st.Code, &st.Name, &st.Region, &postcodes); err != nil {
			return err
		}
		st.Postcodes = splitPostcodes(postcodes)
		country = strings.ToUpper(country)
		by[country] = append(by[country], st)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	statesCache.Store(&statesSnapshot{byCountry: by, at: time.Now()})
	return nil
}

func splitPostcodes(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(p), " ", "")); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// StateFromPostcode is the state a postcode belongs to ("" when unknown):
// the state with the longest matching postcode prefix.
func StateFromPostcode(country, postcode string) string {
	pc := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(postcode), " ", ""))
	if pc == "" {
		return ""
	}
	best, bestLen := "", 0
	for _, st := range statesOf(country) {
		for _, p := range st.Postcodes {
			if len(p) > bestLen && strings.HasPrefix(pc, p) {
				best, bestLen = st.Code, len(p)
			}
		}
	}
	return best
}

// StateCountry is a country's states, for the back office.
type StateCountry struct {
	Country string `json:"country"`
	Name    string `json:"name"`
	Count   int    `json:"count"`
}

// StateCountries lists the countries the table has states for.
func (s *Store) StateCountries(ctx context.Context, lang string) ([]StateCountry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT country, COUNT(*) FROM `+s.T("cwmerch_states")+` GROUP BY country`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StateCountry{}
	for rows.Next() {
		var c StateCountry
		if err := rows.Scan(&c.Country, &c.Count); err != nil {
			return nil, err
		}
		c.Country = strings.ToUpper(c.Country)
		c.Name = countryName(c.Country, lang)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, rows.Err()
}

// CountryStates are a country's states, read from the table (not the cache).
func (s *Store) CountryStates(ctx context.Context, country string) ([]State, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT code, name, region, postcodes FROM `+s.T("cwmerch_states")+` WHERE country = ? ORDER BY position, code`,
		strings.ToUpper(country))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []State{}
	for rows.Next() {
		var st State
		var pc string
		if err := rows.Scan(&st.Code, &st.Name, &st.Region, &pc); err != nil {
			return nil, err
		}
		st.Postcodes = splitPostcodes(pc)
		out = append(out, st)
	}
	return out, rows.Err()
}

var postcodePrefixRe = regexp.MustCompile(`^[A-Z0-9-]{1,10}$`)

// SaveCountryStates replaces a country's states (the whole ordered list; an
// empty list removes them: the address forms then show a free text).
func (s *Store) SaveCountryStates(ctx context.Context, country string, states []State) ([]State, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if _, ok := countryIndex[country]; !ok {
		return nil, refuse(400, "errors.invalidCountry", "Unknown country")
	}
	if len(states) > 500 {
		return nil, refuse(400, "errors.statesTooMany", "500 states at most per country")
	}
	seen := map[string]bool{}
	clean := make([]State, 0, len(states))
	for _, st := range states {
		st.Code, st.Name, st.Region = strings.TrimSpace(st.Code), strings.TrimSpace(st.Name), strings.TrimSpace(st.Region)
		if st.Code == "" || st.Name == "" || len(st.Code) > 64 || len(st.Name) > 191 || len(st.Region) > 191 {
			return nil, refuse(400, "errors.stateInvalid", "Each state needs a code (64 characters at most) and a name")
		}
		if seen[strings.ToLower(st.Code)] {
			return nil, refuse(400, "errors.stateDuplicate", "Two states have the code "+st.Code)
		}
		seen[strings.ToLower(st.Code)] = true
		pcs := splitPostcodes(strings.Join(st.Postcodes, ","))
		for _, p := range pcs {
			if !postcodePrefixRe.MatchString(p) {
				return nil, refuse(400, "errors.statePostcode", "Invalid postcode prefix "+p+" ("+st.Name+")")
			}
		}
		st.Postcodes = pcs
		clean = append(clean, st)
	}
	err := s.DB.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("cwmerch_states")+` WHERE country = ?`, country); err != nil {
			return err
		}
		for i, st := range clean {
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_states")+` (country, code, name, region, postcodes, position) VALUES (?, ?, ?, ?, ?, ?)`,
				country, st.Code, st.Name, st.Region, strings.Join(st.Postcodes, ","), i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	statesLoadMu.Lock()
	_ = s.reloadStates(ctx)
	statesLoadMu.Unlock()
	return s.CountryStates(ctx, country)
}

// Delivery restricts the delivery to some states and adds a notice under the
// checkout's delivery address ("Delivery in Greater Tunis only").
type Delivery struct {
	// States are "<country>:<state code>" ("TN:Tunis"). A country with none
	// listed is not restricted.
	States []string `json:"states"`
	Notice string   `json:"notice"`
}

const deliverySetting = "delivery"

// DeliveryConfig is the delivery restriction.
func (s *Store) DeliveryConfig(ctx context.Context) Delivery {
	d := Delivery{}
	_, _, _ = s.Setting(ctx, deliverySetting, &d)
	if d.States == nil {
		d.States = []string{}
	}
	return d
}

// SaveDeliveryConfig saves it (states of unknown codes are refused).
func (s *Store) SaveDeliveryConfig(ctx context.Context, d Delivery, by uint64) (Delivery, error) {
	s.EnsureStates(ctx)
	out := Delivery{States: []string{}, Notice: strings.TrimSpace(d.Notice)}
	if len(out.Notice) > 500 {
		return Delivery{}, refuse(400, "errors.deliveryNoticeTooLong", "The delivery notice is too long (500 characters at most)")
	}
	seen := map[string]bool{}
	for _, v := range d.States {
		country, code, ok := strings.Cut(strings.TrimSpace(v), ":")
		country = strings.ToUpper(country)
		known := false
		for _, st := range statesOf(country) {
			if st.Code == code {
				known = true
				break
			}
		}
		if !ok || !known {
			return Delivery{}, refuse(400, "errors.deliveryStateUnknown", "Unknown state: "+v)
		}
		if k := country + ":" + code; !seen[k] {
			seen[k] = true
			out.States = append(out.States, k)
		}
	}
	if err := s.SaveSetting(ctx, deliverySetting, out, by); err != nil {
		return Delivery{}, err
	}
	return out, nil
}

// DeliveryAllowed: may an order be delivered to this address? (true when its
// country is not restricted). The state may be deduced from the postcode.
func (d Delivery) DeliveryAllowed(a Address) bool {
	country := strings.ToUpper(a.Country)
	restricted := false
	state := a.State
	if state == "" {
		state = StateFromPostcode(country, a.Postcode)
	}
	for _, v := range d.States {
		c, code, _ := strings.Cut(v, ":")
		if c != country {
			continue
		}
		restricted = true
		if strings.EqualFold(code, state) {
			return true
		}
	}
	return !restricted
}

// DeliveryStateNames are the names of the states a country is restricted to.
func (d Delivery) DeliveryStateNames(country string) []string {
	var out []string
	for _, v := range d.States {
		if c, code, _ := strings.Cut(v, ":"); strings.EqualFold(c, country) {
			out = append(out, CountryStateName(c, code))
		}
	}
	return out
}
