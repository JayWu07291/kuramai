package syncer

import (
	"context"
	"encoding/json"
	"net/url"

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
	entries := make([]entry, len(paths))
	fetched := map[string]entry{}
	fetch := func(i int) (err error) {
		entries[i], err = s.fetch(ctx, paths[i])
		fetched[paths[i]] = entries[i]
		return err
	}
	if err := fetch(0); err != nil {
		return zero, err
	}
	outdated := func() []int {
		var out []int
		for i, e := range entries {
			if !s.cache.current(e) {
				out = append(out, i)
			}
		}
		return out
	}
	for range maxRounds {
		for _, i := range outdated() {
			if e, ok := s.cache.loadCurrent(paths[i]); ok {
				entries[i] = e
				delete(fetched, paths[i])
				continue
			}
			if err := fetch(i); err != nil {
				return zero, err
			}
		}
	}
	if len(outdated()) == 0 {
		s.cache.store(began, fetched)
	}
	bodies := make([]json.RawMessage, len(entries))
	for i, e := range entries {
		bodies[i] = e.Body
	}
	return decode(bodies)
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
