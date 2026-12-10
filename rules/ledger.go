package rules

import (
	"maps"
	"slices"
	"strings"
)

type Settings struct {
	PaymentAccounts []PaymentAccount
	Categories      []Category
	Subcategories   []Subcategory
	Tags            []Tag
	Merchants       []Merchant
	RecurringRules  []RecurringRule
	Budget          Budget
}

type Ledger struct {
	version  int64
	settings Settings
	txs      map[string]TransactionRow
}

func NewLedger(version int64, s Settings) Ledger {
	return Ledger{version: version, settings: s, txs: map[string]TransactionRow{}}
}

func (l Ledger) Version() int64 { return l.version }

func (l Ledger) Settings() Settings { return l.settings }

func (l Ledger) Transaction(id string) (TransactionRow, bool) {
	t, ok := l.txs[id]
	return t, ok
}

func (l Ledger) Transactions() []TransactionRow {
	out := make([]TransactionRow, 0, len(l.txs))
	for _, id := range slices.Sorted(maps.Keys(l.txs)) {
		out = append(out, l.txs[id])
	}
	return out
}

func (l Ledger) WithTransactions(txs ...TransactionRow) Ledger {
	n := l.clone()
	for _, t := range txs {
		n.txs[t.ID] = t
	}
	return n
}

func (l Ledger) clone() Ledger {
	n := l
	n.txs = maps.Clone(l.txs)
	if n.txs == nil {
		n.txs = map[string]TransactionRow{}
	}
	return n
}

func (l Ledger) Apply(c Commit, version int64) Ledger {
	n := l.clone()
	n.version = version
	for _, rows := range [][]TransactionRow{c.Rows.InsertTransactions, c.Rows.UpdateTransactions} {
		for _, r := range rows {
			if tags, ok := c.Rows.TxTags[r.ID]; ok {
				r.TagIDs = slices.Clone(tags)
			}
			n.txs[r.ID] = r
		}
	}
	n.settings = applySettings(l.settings, c.Rows)
	return n
}

func applySettings(s Settings, r Rows) Settings {
	for _, a := range r.PaymentAccounts {
		s.PaymentAccounts = upsert(s.PaymentAccounts, a, func(x PaymentAccount) string { return x.ID })
	}
	for _, c := range r.Categories {
		s.Categories = upsert(s.Categories, c, func(x Category) string { return x.ID })
	}
	for _, sub := range r.Subcategories {
		s.Subcategories = upsert(s.Subcategories, sub, func(x Subcategory) string { return x.ID })
	}
	for _, t := range r.Tags {
		s.Tags = upsert(s.Tags, t, func(x Tag) string { return x.ID })
	}
	for _, m := range r.Merchants {
		s.Merchants = upsert(s.Merchants, m, func(x Merchant) string { return x.ID })
	}
	for _, rule := range r.RecurringRules {
		s.RecurringRules = upsert(s.RecurringRules, rule, func(x RecurringRule) string { return x.ID })
	}
	if r.Budget != nil {
		s.Budget = *r.Budget
	}
	return s
}

func (l Ledger) BookBalance(accountID string) int64 {
	var b int64
	for _, t := range l.txs {
		if t.live() {
			b += t.DeltaOn(accountID)
		}
	}
	return b
}

func (l Ledger) MonthTotals(month string) (exp, inc int64) {
	kinds := map[string]Kind{}
	for _, s := range l.settings.Subcategories {
		kinds[s.ID] = s.Kind
	}
	for _, t := range l.txs {
		if !t.live() || t.SubcategoryID == nil || !strings.HasPrefix(t.Date, month+"-") {
			continue
		}
		switch kinds[*t.SubcategoryID] {
		case KindExpense:
			exp += t.SubcatAmount
		case KindIncome:
			inc += t.SubcatAmount
		}
	}
	return exp, inc
}

func accountsByID(s Settings) map[string]PaymentAccount {
	out := map[string]PaymentAccount{}
	for _, a := range s.PaymentAccounts {
		out[a.ID] = a
	}
	return out
}
