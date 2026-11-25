package screen

import (
	"fmt"
	"slices"
	"strings"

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
	Icon, Color   string
	Transfer      bool
	Amount        Money
	HomeNote      string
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
	total := tonedBySymbol(day.sum)
	day.Total = &total
}

func markQueued(rows []HomeRow, t rules.StoredTransaction) {
	foreign := t.PendingFill || slices.ContainsFunc(t.Postings, func(p rules.StoredPosting) bool {
		return p.OrigCurrency != nil && *p.OrigCurrency != rules.HomeCurrency
	})
	for i := range rows {
		rows[i].Queued = true
		if foreign {
			rows[i].HomeNote = calculatedOnline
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
	accounts      map[string]rules.PaymentAccount
	merchants     map[string]string
	subcategories map[string]rules.Subcategory
	fxGainLoss    string
}

func namesOf(s rules.Settings) names {
	n := names{accounts: map[string]rules.PaymentAccount{}, merchants: map[string]string{}, subcategories: map[string]rules.Subcategory{}}
	for _, a := range s.PaymentAccounts {
		n.accounts[a.ID] = a
	}
	for _, m := range s.Merchants {
		n.merchants[m.ID] = m.Name
	}
	for _, c := range s.Subcategories {
		n.subcategories[c.ID] = c
		if c.ID == rules.FxGainLossID {
			n.fxGainLoss = c.Name
		}
	}
	return n
}

func rowsOf(t rules.StoredTransaction, n names) ([]HomeRow, error) {
	row := HomeRow{Key: t.ID, TxID: t.ID, Title: t.Item}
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
	row.Icon, row.Color = n.style(subcategoryOf(t))
	row.Amount, row.HomeNote = entryAmount(t)
	return []HomeRow{row}, nil
}

func (n names) style(subcategoryID string) (icon, color string) {
	s := n.subcategories[subcategoryID]
	return s.Icon, s.Color
}

func subcategoryOf(t rules.StoredTransaction) string {
	for _, p := range t.Postings {
		if p.SubcategoryID != nil {
			return *p.SubcategoryID
		}
	}
	return ""
}

func entryAmount(t rules.StoredTransaction) (Money, string) {
	currency, orig := rules.HomeCurrency, int64(0)
	for _, p := range t.Postings {
		if p.SubcategoryID != nil && p.OrigCurrency != nil && *p.OrigCurrency != rules.HomeCurrency && p.OrigAmount != nil {
			currency = *p.OrigCurrency
			orig -= *p.OrigAmount
		}
	}
	if currency == rules.HomeCurrency {
		return homeAmount(t), ""
	}
	return bySymbol(orig, currency), homeNote(t, contribution(t))
}

func homeAmount(t rules.StoredTransaction) Money {
	if t.PendingFill {
		return Money{Text: Unknown}
	}
	return bySymbol(contribution(t), rules.HomeCurrency)
}

func homeNote(t rules.StoredTransaction, amount int64) string {
	if t.PendingFill {
		return rules.HomeCurrency + " " + Unknown
	}
	s := FormatAmount(amount, rules.HomeCurrency)
	if estimated(t) {
		s += " " + estimateNote
	}
	return s
}

const estimateNote = "估算"

func transferRows(t rules.StoredTransaction, e rules.Transfer, row HomeRow, n names) []HomeRow {
	from, to := n.accounts[e.FromAccountID], n.accounts[e.ToAccountID]
	exchange := from.Currency != to.Currency
	row.Detail, row.Transfer = from.Name+" → "+to.Name, true
	row.Amount = bySymbol(rules.Signed(rules.KindTransfer, e.Amount), from.Currency)
	if exchange && to.Currency != rules.HomeCurrency {
		row.Amount = bySymbol(e.ToAmount, to.Currency)
	}
	if from.Currency != rules.HomeCurrency || to.Currency != rules.HomeCurrency {
		row.HomeNote = homeNote(t, postingOn(t, e.ToAccountID))
	}
	switch {
	case row.Title == "" && exchange:
		row.Title = "兌換"
	case row.Title == "":
		row.Title = "轉帳"
	}
	rows := []HomeRow{row}
	if inSummary(t) {
		icon, color := n.style(rules.FxGainLossID)
		rows = append(rows, HomeRow{Key: t.ID + "/" + rules.FxGainLossID, TxID: t.ID, Title: n.fxGainLoss, Icon: icon, Color: color, Amount: homeAmount(t)})
	}
	return rows
}

func postingOn(t rules.StoredTransaction, accountID string) int64 {
	for _, p := range t.Postings {
		if p.PaymentAccountID != nil && *p.PaymentAccountID == accountID {
			return p.Amount
		}
	}
	return 0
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
	return withTone(Money{Text: FormatSigned(amount, rules.HomeCurrency)}, amount)
}

func tonedBySymbol(amount int64) Money {
	return withTone(bySymbol(amount, rules.HomeCurrency), amount)
}

func bySymbol(amount int64, currency string) Money {
	return Money{Text: symbolOf(currency) + formatNumber(amount)}
}

func symbolOf(currency string) string {
	label := currencyLabels[currency]
	if i := strings.LastIndex(label, " "); i >= 0 {
		return label[i+1:]
	}
	return currency + " "
}

func withTone(m Money, amount int64) Money {
	switch {
	case amount > 0:
		m.Tone = ToneIncome
	case amount < 0:
		m.Tone = ToneExpense
	}
	return m
}
