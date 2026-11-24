package rules

import (
	"maps"
	"slices"
	"strings"
	"time"
)

type Settings struct {
	PaymentAccounts []PaymentAccount
	Subcategories   []Subcategory
	Categories      []Category
	Tags            []Tag
	Merchants       []Merchant
}

type Ledger struct {
	version    int
	settings   Settings
	txs        map[string]StoredTransaction
	currencies map[string]bool
	accounts   map[string]bool
}

func NewLedger(version int, s Settings) Ledger {
	return Ledger{version: version, settings: s, txs: map[string]StoredTransaction{}, currencies: map[string]bool{}, accounts: map[string]bool{}}
}

func (l Ledger) Version() int { return l.version }

func (l Ledger) Settings() Settings { return l.settings }

func (l Ledger) Transaction(id string) (StoredTransaction, bool) {
	t, ok := l.txs[id]
	return t, ok
}

func (l Ledger) clone() Ledger {
	n := l
	n.txs, n.currencies, n.accounts = maps.Clone(l.txs), maps.Clone(l.currencies), maps.Clone(l.accounts)
	if n.txs == nil {
		n.txs = map[string]StoredTransaction{}
	}
	if n.currencies == nil {
		n.currencies = map[string]bool{}
	}
	if n.accounts == nil {
		n.accounts = map[string]bool{}
	}
	return n
}

func (l Ledger) with(version int, txs []StoredTransaction) (Ledger, error) {
	if version != l.version {
		return Ledger{}, &LedgerVersionError{Ledger: l.version, Read: version}
	}
	n := l.clone()
	for _, t := range txs {
		n.txs[t.ID] = t
	}
	return n, nil
}

func (l Ledger) WithTransactions(version int, txs []StoredTransaction) (Ledger, error) {
	return l.with(version, txs)
}

func (l Ledger) WithCurrency(version int, currency string, txs []StoredTransaction) (Ledger, error) {
	n, err := l.with(version, txs)
	if err == nil {
		n.currencies[currency] = true
	}
	return n, err
}

func (l Ledger) WithAccount(version int, accountID string, txs []StoredTransaction) (Ledger, error) {
	n, err := l.with(version, txs)
	if err == nil {
		n.accounts[accountID] = true
	}
	return n, err
}

func (l Ledger) Apply(c Commit, version int) Ledger {
	n := l.clone()
	n.version = version
	targets := map[string]*int{}
	for _, t := range c.Targets {
		targets[t.TxID] = t.Version
	}
	postings := map[string][]StoredPosting{}
	for _, p := range c.Rows.Postings {
		postings[p.TxID] = append(postings[p.TxID], StoredPosting{
			PaymentAccountID: p.PaymentAccountID, SubcategoryID: p.SubcategoryID, Amount: p.Amount,
			OrigCurrency: p.OrigCurrency, OrigAmount: p.OrigAmount, FxRate: p.FxRate, IsEstimate: p.IsEstimate,
		})
	}
	for _, row := range c.Rows.Transactions {
		old := n.txs[row.ID]
		t := StoredTransaction{TransactionRow: row, Version: old.Version, Postings: postings[row.ID]}
		if v, ok := targets[row.ID]; ok {
			t.Version = 1
			if v != nil {
				t.Version = *v + 1
			}
		}
		if row.DeletedAt != nil {
			t.Postings = old.Postings
		}
		n.txs[row.ID] = t
	}
	n.settings = applySettings(l.settings, c.Rows)
	return n
}

func SettingsOf(r Rows) Settings { return applySettings(Settings{}, r) }

func applySettings(s Settings, r Rows) Settings {
	for _, a := range r.PaymentAccounts {
		s.PaymentAccounts = upsert(s.PaymentAccounts, PaymentAccount{
			ID: a.ID, Name: a.Name, Currency: a.Currency, IsCash: a.IsCash, Icon: deref(a.Icon), SortOrder: a.SortOrder, Archived: a.Archived,
		}, func(x PaymentAccount) string { return x.ID })
	}
	for _, c := range r.Categories {
		s.Categories = upsert(s.Categories, Category{
			ID: c.ID, Kind: c.Kind, Name: c.Name, Icon: deref(c.Icon), Color: deref(c.Color), SortOrder: c.SortOrder, Archived: c.Archived,
		}, func(x Category) string { return x.ID })
	}
	for _, sub := range r.Subcategories {
		category, _ := find(s.Categories, func(c Category) bool { return c.ID == sub.CategoryID })
		s.Subcategories = upsert(s.Subcategories, Subcategory{
			ID: sub.ID, CategoryID: sub.CategoryID, Kind: category.Kind, Name: sub.Name, Icon: deref(sub.Icon), Color: deref(sub.Color),
			SortOrder: sub.SortOrder, IsSystem: sub.IsSystem, Archived: sub.Archived,
		}, func(x Subcategory) string { return x.ID })
	}
	for _, t := range r.Tags {
		s.Tags = upsert(s.Tags, Tag(t), func(x Tag) string { return x.ID })
	}
	for _, m := range r.Merchants {
		s.Merchants = upsert(s.Merchants, Merchant{ID: m.ID, Name: m.Name, Last: Prefill{
			SubcategoryID: deref(m.LastSubcategoryID), PaymentAccountID: deref(m.LastPaymentAccountID), Item: deref(m.LastItem),
		}}, func(x Merchant) string { return x.ID })
	}
	return s
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func (l Ledger) BookBalance(accountID, date, exclude string) (int64, error) {
	opening, ok := l.openingOf(accountID)
	if !ok {
		return 0, &MissingError{Items: []MissingItem{{Kind: MissingAccount, ID: accountID}}}
	}
	var balance int64
	for _, t := range l.live() {
		if t.ID == exclude || t.Date > date || t.Date < opening {
			continue
		}
		for _, p := range t.Postings {
			if p.PaymentAccountID != nil && *p.PaymentAccountID == accountID {
				balance += p.side()
			}
		}
	}
	return balance, nil
}

type FxPool struct {
	Balance int64
	Cost    int64
}

func (p FxPool) CostOf(orig int64) int64 {
	if p.Balance <= 0 {
		return 0
	}
	return mulDivSigned(orig, p.Cost, p.Balance)
}

func (p FxPool) Rate() (float64, bool) {
	if p.Balance <= 0 {
		return 0, false
	}
	return *rateOf(p.Cost, p.Balance), true
}

func (l Ledger) FxCost(currency, date string) (FxPool, error) {
	if !l.currencies[currency] {
		return FxPool{}, &MissingError{Items: []MissingItem{{Kind: MissingCurrency, ID: currency}}}
	}
	accounts := accountsByID(l.settings)
	entries := map[string]Entry{}
	var txs []replayTx
	for _, t := range l.live() {
		e, err := Decode(t)
		if err != nil {
			return FxPool{}, err
		}
		entries[t.ID] = e
		if t.Date > date || !slices.ContainsFunc(accountsOf(e), func(id string) bool { return accounts[id].Currency == currency }) {
			continue
		}
		txs = append(txs, replayTx{row: t.TransactionRow, entry: e, rate: marketRateOf(t)})
	}
	_, state, err := walk(txs, l.settings, Rates{}, openingsOf(entries), nil)
	if err != nil {
		return FxPool{}, err
	}
	p := state.poolOf(currency)
	return FxPool{Balance: p.balance, Cost: p.cost}, nil
}

func (l Ledger) live() []StoredTransaction {
	ids := slices.Sorted(maps.Keys(l.txs))
	out := make([]StoredTransaction, 0, len(ids))
	for _, id := range ids {
		if t := l.txs[id]; t.DeletedAt == nil {
			out = append(out, t)
		}
	}
	return out
}

func (l Ledger) openingDate(accountID string) string {
	if t, ok := l.txs[OpeningTxID(accountID)]; ok && t.DeletedAt == nil {
		return t.Date
	}
	return ""
}

func (l Ledger) openingOf(accountID string) (string, bool) {
	if !l.accounts[accountID] {
		return "", false
	}
	return l.openingDate(accountID), true
}

type missing struct {
	currencies, accounts map[string]bool
	rates                map[RateDay]bool
	unavailable          []RateDay
}

func (m *missing) required(rates Rates, d RateDay) *float64 {
	if rate := rates.lookup(d); rate != nil {
		return rate
	}
	if !rates.unavailable(d) {
		m.rate(d, true)
	} else if !slices.Contains(m.unavailable, d) {
		m.unavailable = append(m.unavailable, d)
	}
	return nil
}

func (m *missing) rate(d RateDay, required bool) {
	if m.rates == nil {
		m.rates = map[RateDay]bool{}
	}
	m.rates[d] = m.rates[d] || required
}

func (m *missing) currency(c string) {
	if m.currencies == nil {
		m.currencies = map[string]bool{}
	}
	m.currencies[c] = true
}

func (m *missing) account(id string) {
	if m.accounts == nil {
		m.accounts = map[string]bool{}
	}
	m.accounts[id] = true
}

func (m *missing) err() error {
	if len(m.unavailable) > 0 {
		return rateUnavailable(m.unavailable)
	}
	var items []MissingItem
	for _, c := range slices.Sorted(maps.Keys(m.currencies)) {
		items = append(items, MissingItem{Kind: MissingCurrency, ID: c})
	}
	for _, a := range slices.Sorted(maps.Keys(m.accounts)) {
		items = append(items, MissingItem{Kind: MissingAccount, ID: a})
	}
	days := slices.SortedFunc(maps.Keys(m.rates), func(a, b RateDay) int {
		if a.Currency != b.Currency {
			return strings.Compare(a.Currency, b.Currency)
		}
		return strings.Compare(a.Date, b.Date)
	})
	for _, d := range days {
		items = append(items, MissingItem{Kind: MissingMarketRate, ID: d.Currency, Date: d.Date, Required: m.rates[d]})
	}
	if len(items) == 0 {
		return nil
	}
	return &MissingError{Items: items}
}

type AssembleInput struct {
	Changes []Change
	Now     time.Time
	Rates   Rates
	Actor   string
}
