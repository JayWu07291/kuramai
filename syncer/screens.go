package syncer

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

type SummaryCell struct {
	SubcategoryID *string `json:"subcategory_id"`
	Amount        int64   `json:"amount"`
}

type Month struct {
	Transactions []rules.StoredTransaction
	Summary      []SummaryCell
	Settings     rules.Settings
}

const (
	paymentAccountsPath = "/api/payment-accounts"
	categoriesPath      = "/api/categories"
	merchantsPath       = "/api/merchants"
)

func monthPaths(month string) []string {
	q := "?" + url.Values{"month": {month}}.Encode()
	return []string{"/api/transactions" + q, "/api/monthly-summary" + q, paymentAccountsPath, categoriesPath, merchantsPath}
}

func (s *Sync) CachedMonth(month string) (Month, bool) {
	return cached(s, monthPaths(month), decodeMonth)
}

func (s *Sync) ReadMonth(ctx context.Context, month string) (Month, error) {
	return read(ctx, s, monthPaths(month), decodeMonth)
}

type screenBody struct {
	Transactions    []rules.StoredTransaction `json:"transactions"`
	MonthlySummary  []SummaryCell             `json:"monthly_summary"`
	PaymentAccounts []rules.PaymentAccountRow `json:"payment_accounts"`
	Categories      []rules.CategoryRow       `json:"categories"`
	Subcategories   []rules.SubcategoryRow    `json:"subcategories"`
	Merchants       []rules.MerchantRow       `json:"merchants"`
	Balances        []AccountBalance          `json:"balances"`
}

func decodeMonth(bodies []json.RawMessage) (Month, error) {
	var b screenBody
	if err := decodeInto(&b, bodies); err != nil {
		return Month{}, err
	}
	return Month{Transactions: b.Transactions, Summary: b.MonthlySummary, Settings: settingsOf(b)}, nil
}

func decodeInto(v any, bodies []json.RawMessage) error {
	for _, body := range bodies {
		if err := json.Unmarshal(body, v); err != nil {
			return err
		}
	}
	return nil
}

func settingsOf(b screenBody) rules.Settings {
	return rules.SettingsOf(rules.Rows{
		PaymentAccounts: b.PaymentAccounts, Categories: b.Categories, Subcategories: b.Subcategories, Merchants: b.Merchants,
	})
}

func cached[T any](s *Sync, paths []string, decode func([]json.RawMessage) (T, error)) (T, bool) {
	var zero T
	bodies := make([]json.RawMessage, len(paths))
	for i, p := range paths {
		e, ok := s.cache.load(p)
		if !ok {
			return zero, false
		}
		bodies[i] = e.Body
	}
	v, err := decode(bodies)
	return v, err == nil
}

const maxRounds = 3

func read[T any](ctx context.Context, s *Sync, paths []string, decode func([]json.RawMessage) (T, error)) (T, error) {
	var zero T
	began := s.cache.now()
	entries := map[string]entry{}
	fetched := map[string]entry{}
	fetch := func(paths []string) error {
		got, err := s.fetchTogether(ctx, paths)
		maps.Copy(entries, got)
		maps.Copy(fetched, got)
		return err
	}
	outdated := func() []string {
		return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return s.cache.current(entries[p]) })
	}
	first := slices.DeleteFunc(slices.Clone(paths[1:]), s.cache.isConfirmed)
	if err := fetch(append(first, paths[0])); err != nil {
		return zero, err
	}
	for range maxRounds {
		var stale []string
		for _, p := range outdated() {
			if e, ok := s.cache.loadCurrent(p); ok {
				entries[p] = e
				delete(fetched, p)
			} else {
				stale = append(stale, p)
			}
		}
		if err := fetch(stale); err != nil {
			return zero, err
		}
	}
	if len(outdated()) == 0 {
		s.cache.store(began, fetched)
	}
	bodies := make([]json.RawMessage, len(paths))
	for i, p := range paths {
		bodies[i] = entries[p].Body
	}
	return decode(bodies)
}

func (s *Sync) fetchTogether(ctx context.Context, paths []string) (map[string]entry, error) {
	type result struct {
		path  string
		entry entry
		err   error
	}
	results := make(chan result, len(paths))
	for _, p := range paths {
		go func() {
			e, err := s.fetch(ctx, p)
			results <- result{p, e, err}
		}()
	}
	out := map[string]entry{}
	var err error
	for range paths {
		r := <-results
		if r.err == nil {
			out[r.path] = r.entry
		} else if err == nil || IsLoginRequired(r.err) {
			err = r.err
		}
	}
	return out, err
}

type AccountBalance struct {
	PaymentAccountID string `json:"payment_account_id"`
	Amount           int64  `json:"amount"`
	OrigAmount       *int64 `json:"orig_amount"`
}

type Accounts struct {
	PaymentAccounts []rules.PaymentAccount
	Balances        []AccountBalance
}

var accountsPaths = []string{"/api/balances", paymentAccountsPath}

func (s *Sync) CachedAccounts() (Accounts, bool) {
	return cached(s, accountsPaths, decodeAccounts)
}

func (s *Sync) ReadAccounts(ctx context.Context) (Accounts, error) {
	return read(ctx, s, accountsPaths, decodeAccounts)
}

func decodeAccounts(bodies []json.RawMessage) (Accounts, error) {
	var b screenBody
	if err := decodeInto(&b, bodies); err != nil {
		return Accounts{}, err
	}
	return Accounts{PaymentAccounts: settingsOf(b).PaymentAccounts, Balances: b.Balances}, nil
}
