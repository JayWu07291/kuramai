package syncer

import (
	"context"
	"encoding/json"
	"net/url"

	"github.com/JayWu07291/kuramai/rules"
)

type SummaryCell struct {
	PaymentAccountID *string `json:"payment_account_id"`
	SubcategoryID    *string `json:"subcategory_id"`
	Amount           int64   `json:"amount"`
	OrigAmount       *int64  `json:"orig_amount"`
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
	Balances        []Balance                 `json:"balances"`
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
	var s rules.Settings
	for _, a := range b.PaymentAccounts {
		s.PaymentAccounts = append(s.PaymentAccounts, rules.PaymentAccount{
			ID: a.ID, Name: a.Name, Currency: a.Currency, IsCash: a.IsCash, Icon: text(a.Icon), SortOrder: a.SortOrder, Archived: a.Archived,
		})
	}
	kinds := map[string]rules.Kind{}
	for _, c := range b.Categories {
		kinds[c.ID] = c.Kind
		s.Categories = append(s.Categories, rules.Category{
			ID: c.ID, Kind: c.Kind, Name: c.Name, Icon: text(c.Icon), Color: text(c.Color), SortOrder: c.SortOrder, Archived: c.Archived,
		})
	}
	for _, c := range b.Subcategories {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{
			ID: c.ID, CategoryID: c.CategoryID, Kind: kinds[c.CategoryID], Name: c.Name, Icon: text(c.Icon), Color: text(c.Color),
			SortOrder: c.SortOrder, IsSystem: c.IsSystem, Archived: c.Archived,
		})
	}
	for _, m := range b.Merchants {
		s.Merchants = append(s.Merchants, rules.Merchant{ID: m.ID, Name: m.Name, Last: rules.Prefill{
			SubcategoryID: text(m.LastSubcategoryID), PaymentAccountID: text(m.LastPaymentAccountID), Item: text(m.LastItem),
		}})
	}
	return s
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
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
	began := s.cache.sending()
	entries := make([]entry, len(paths))
	var err error
	if entries[0], err = s.fetchScreen(ctx, began, paths[0]); err != nil {
		return zero, err
	}
	for range maxRounds {
		settled := true
		for i, p := range paths {
			if s.cache.current(entries[i]) {
				continue
			}
			if e, ok := s.cache.load(p); ok && s.cache.current(e) {
				entries[i] = e
				continue
			}
			settled = false
			if entries[i], err = s.fetchScreen(ctx, began, p); err != nil {
				return zero, err
			}
		}
		if settled {
			break
		}
	}
	bodies := make([]json.RawMessage, len(entries))
	for i, e := range entries {
		bodies[i] = e.Body
	}
	return decode(bodies)
}

func (s *Sync) fetchScreen(ctx context.Context, began sending, path string) (entry, error) {
	e, err := s.fetch(ctx, path)
	if err == nil {
		s.cache.store(began, path, e)
	}
	return e, err
}

type Balance struct {
	PaymentAccountID string `json:"payment_account_id"`
	Amount           int64  `json:"amount"`
	OrigAmount       *int64 `json:"orig_amount"`
}

type Accounts struct {
	PaymentAccounts []rules.PaymentAccount
	Balances        []Balance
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
