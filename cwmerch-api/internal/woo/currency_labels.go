package woo

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strings"
)

// The currency labels (cwmerch_currency_labels, a decision table): the ways
// an amount may show its currency ("TND", "DT", "د.ت"), offered in Settings >
// Shop > Currency display; the shop picks one (ShopConfig.CurrencySymbol).

var currencyCodeRe = regexp.MustCompile(`^[A-Z]{3}$`)

// CurrencyLabelSet is a currency with its labels, ordered.
type CurrencyLabelSet struct {
	Currency string   `json:"currency"`
	Symbol   string   `json:"symbol"`
	Labels   []string `json:"labels"`
}

// defaultCurrencyLabels: the ISO code and the symbol (a currency with no row).
func defaultCurrencyLabels(code string) []string {
	out := []string{code}
	if sym := CurrencySymbol(code); sym != code {
		out = append(out, sym)
	}
	return out
}

// CurrencyLabels lists a currency's labels (its code and symbol when the
// table has none for it).
func (s *Store) CurrencyLabels(ctx context.Context, code string) ([]string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	rows, err := s.DB.QueryContext(ctx, `SELECT label FROM `+s.T("cwmerch_currency_labels")+` WHERE currency = ? ORDER BY position, label`, code)
	if err != nil {
		return defaultCurrencyLabels(code), err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return defaultCurrencyLabels(code), nil
	}
	return out, nil
}

// AllCurrencyLabels lists every currency: those of the table and those
// cwmerch knows a symbol of, by code.
func (s *Store) AllCurrencyLabels(ctx context.Context) ([]CurrencyLabelSet, error) {
	by := map[string][]string{}
	rows, err := s.DB.QueryContext(ctx, `SELECT currency, label FROM `+s.T("cwmerch_currency_labels")+` ORDER BY currency, position, label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c, l string
		if err := rows.Scan(&c, &l); err != nil {
			return nil, err
		}
		c = strings.ToUpper(c)
		by[c] = append(by[c], l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range CurrencyCodes() {
		if _, ok := by[c]; !ok {
			by[c] = defaultCurrencyLabels(c)
		}
	}
	out := make([]CurrencyLabelSet, 0, len(by))
	for c, ls := range by {
		out = append(out, CurrencyLabelSet{Currency: c, Symbol: CurrencySymbol(c), Labels: ls})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Currency < out[j].Currency })
	return out, nil
}

// NormalizeCurrencyLabels validates a currency's labels (trimmed, unique, in order).
func NormalizeCurrencyLabels(code string, labels []string) (string, []string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !currencyCodeRe.MatchString(code) {
		return "", nil, refuse(400, "errors.invalidCurrency", "A currency is a 3-letter ISO 4217 code (TND)")
	}
	out := []string{}
	seen := map[string]bool{}
	for _, l := range labels {
		l = strings.TrimSpace(l)
		if l == "" || len([]rune(l)) > 32 {
			return "", nil, refuse(400, "errors.currencyLabelInvalid", "A currency label is 1 to 32 characters long")
		}
		if seen[l] {
			return "", nil, refuse(400, "errors.currencyLabelDuplicate", "The same label is given twice: "+l)
		}
		seen[l] = true
		out = append(out, l)
	}
	if len(out) > 20 {
		return "", nil, refuse(400, "errors.currencyLabelInvalid", "20 labels at most per currency")
	}
	return code, out, nil
}

// SaveCurrencyLabels replaces a currency's labels (the whole ordered list;
// [] = back to its code and symbol).
func (s *Store) SaveCurrencyLabels(ctx context.Context, code string, labels []string) ([]string, error) {
	code, labels, err := NormalizeCurrencyLabels(code, labels)
	if err != nil {
		return nil, err
	}
	err = s.DB.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("cwmerch_currency_labels")+` WHERE currency = ?`, code); err != nil {
			return err
		}
		for i, l := range labels {
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_currency_labels")+` (currency, label, position) VALUES (?, ?, ?)`, code, l, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.CurrencyLabels(ctx, code)
}
