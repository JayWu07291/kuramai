package screen

import (
	"fmt"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type Tone int

const (
	ToneNone Tone = iota
	ToneIncome
	ToneExpense
)

type Money struct {
	Text string
	Tone Tone
}

const Unknown = "—"

type HomeRow struct {
	Key, TxID     string
	Title, Detail string
	Amount        Money
	Received      string
	Estimate      bool
	Queued        bool
}

const calculatedOnline = "上線後計算"

type HomeDay struct {
	Date, Label string
	Total       *Money
	Rows        []HomeRow

	sum int64
}

type Home struct {
	Expense, Income, Balance Money
	Days                     []HomeDay
	QueuedNote               string
}

func BuildHome(m syncer.Month) (Home, error) { return buildHome(m, nil, nil) }

func buildHome(m syncer.Month, queued map[string]bool, base []rules.StoredTransaction) (Home, error) {
	expense, income, err := totals(m)
	if err != nil {
		return Home{}, err
	}
	h := Home{Expense: signed(-expense), Income: signed(income), Balance: signed(income - expense)}
	names := namesOf(m.Settings)
	cached := map[string][]rules.StoredTransaction{}
	for _, t := range base {
		if queued[t.ID] {
			cached[t.Date] = append(cached[t.Date], t)
		}
	}
	for _, t := range m.Transactions {
		if t.Kind == string(rules.KindOpeningBalance) {
			continue
		}
		rows, err := rowsOf(t, names)
		if err != nil {
			return Home{}, err
		}
		if queued[t.ID] {
			markQueued(rows, t)
		}
		if n := len(h.Days); n == 0 || h.Days[n-1].Date != t.Date {
			h.Days = append(h.Days, HomeDay{Date: t.Date, Label: dayLabel(t.Date)})
			for _, c := range cached[t.Date] {
				count(&h.Days[len(h.Days)-1], c)
			}
		}
		day := &h.Days[len(h.Days)-1]
		day.Rows = append(day.Rows, rows...)
		if !queued[t.ID] {
			count(day, t)
		}
	}
	return h, nil
}

func count(day *HomeDay, t rules.StoredTransaction) {
	if day.Total == nil && !inSummary(t) {
		return
	}
	var sum int64
	if day.Total != nil {
		sum = day.sum
	}
	day.sum = sum + contribution(t)
	total := signed(day.sum)
	day.Total = &total
}

func markQueued(rows []HomeRow, t rules.StoredTransaction) {
	foreign := t.PendingFill || slices.ContainsFunc(t.Postings, func(p rules.StoredPosting) bool {
		return p.OrigCurrency != nil && *p.OrigCurrency != rules.HomeCurrency
	})
	for i := range rows {
		rows[i].Queued = true
		if foreign {
			rows[i].Amount = Money{Text: calculatedOnline}
		}
	}
}

func totals(m syncer.Month) (expense, income int64, err error) {
	kinds := map[string]rules.Kind{}
	for _, s := range m.Settings.Subcategories {
		kinds[s.ID] = s.Kind
	}
	for _, c := range m.Summary {
		if c.SubcategoryID == nil {
			continue
		}
		switch kinds[*c.SubcategoryID] {
		case rules.KindExpense:
			expense += c.Amount
		case rules.KindIncome:
			income -= c.Amount
		default:
			return 0, 0, fmt.Errorf("月彙總的子類別 %s 不在分類中", *c.SubcategoryID)
		}
	}
	return expense, income, nil
}

type names struct {
	accounts   map[string]rules.PaymentAccount
	merchants  map[string]string
	fxGainLoss string
}

func namesOf(s rules.Settings) names {
	n := names{accounts: map[string]rules.PaymentAccount{}, merchants: map[string]string{}}
	for _, a := range s.PaymentAccounts {
		n.accounts[a.ID] = a
	}
	for _, m := range s.Merchants {
		n.merchants[m.ID] = m.Name
	}
	for _, c := range s.Subcategories {
		if c.ID == rules.FxGainLossID {
			n.fxGainLoss = c.Name
		}
	}
	return n
}

func rowsOf(t rules.StoredTransaction, n names) ([]HomeRow, error) {
	row := HomeRow{Key: t.ID, TxID: t.ID, Title: t.Item, Estimate: estimated(t)}
	if t.MerchantID != nil && n.merchants[*t.MerchantID] != "" {
		row.Title = n.merchants[*t.MerchantID] + "・" + t.Item
	}
	e, err := rules.Decode(t)
	if err != nil {
		return nil, err
	}
	switch e := e.(type) {
	case rules.Transfer:
		return transferRows(t, e, row, n), nil
	case rules.CashCount:
		row.TxID, row.Detail = "", n.accounts[e.PaymentAccountID].Name
		if len(t.Postings) == 0 {
			row.Amount = Money{Text: "差額 0"}
			return []HomeRow{row}, nil
		}
	}
	row.Amount = amountOf(t)
	return []HomeRow{row}, nil
}

func transferRows(t rules.StoredTransaction, e rules.Transfer, row HomeRow, n names) []HomeRow {
	from, to := n.accounts[e.FromAccountID], n.accounts[e.ToAccountID]
	exchange := from.Currency != to.Currency
	row.Detail = from.Name + " → " + to.Name
	row.Amount = Money{Text: FormatAmount(rules.Signed(rules.KindTransfer, e.Amount), from.Currency)}
	if exchange {
		row.Received = FormatAmount(e.ToAmount, to.Currency)
	}
	switch {
	case row.Title == "" && exchange:
		row.Title = "兌換"
	case row.Title == "":
		row.Title = "轉帳"
	}
	rows := []HomeRow{row}
	if inSummary(t) {
		rows = append(rows, HomeRow{Key: t.ID + "/" + rules.FxGainLossID, TxID: t.ID, Title: n.fxGainLoss, Amount: amountOf(t), Estimate: row.Estimate})
	}
	return rows
}

func amountOf(t rules.StoredTransaction) Money {
	if t.PendingFill {
		return Money{Text: Unknown}
	}
	return signed(contribution(t))
}

func contribution(t rules.StoredTransaction) int64 {
	var sum int64
	for _, p := range t.Postings {
		if p.SubcategoryID != nil {
			sum -= p.Amount
		}
	}
	return sum
}

func inSummary(t rules.StoredTransaction) bool {
	return t.Kind != string(rules.KindTransfer) || contribution(t) != 0
}

func estimated(t rules.StoredTransaction) bool {
	for _, p := range t.Postings {
		if p.IsEstimate {
			return true
		}
	}
	return false
}

func signed(amount int64) Money {
	m := Money{Text: FormatSigned(amount, rules.HomeCurrency)}
	switch {
	case amount > 0:
		m.Tone = ToneIncome
	case amount < 0:
		m.Tone = ToneExpense
	}
	return m
}
