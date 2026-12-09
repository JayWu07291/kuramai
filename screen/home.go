package screen

import (
	"fmt"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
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
	Icon          string
	Swatch        int
	Transfer      bool
	Amount        Money
	HomeNote      string
}

type HomeDay struct {
	Date, Label string
	Total       *Money
	Rows        []HomeRow

	sum int64
}

type Home struct {
	Expense, Income, Balance Money
	Days                     []HomeDay
}

func BuildHome(m Month) (Home, error) {
	expense, income, err := totals(m)
	if err != nil {
		return Home{}, err
	}
	h := Home{Expense: tonedBySymbol(-expense), Income: tonedBySymbol(income), Balance: tonedBySymbol(income - expense)}
	names := namesOf(m.Settings)
	for _, t := range m.Transactions {
		if t.Kind == rules.KindOpeningBalance {
			continue
		}
		rows, err := rowsOf(t, names)
		if err != nil {
			return Home{}, err
		}
		if n := len(h.Days); n == 0 || h.Days[n-1].Date != t.Date {
			h.Days = append(h.Days, HomeDay{Date: t.Date, Label: dayLabel(t.Date)})
		}
		day := &h.Days[len(h.Days)-1]
		day.Rows = append(day.Rows, rows...)
		count(day, t)
	}
	return h, nil
}

func count(day *HomeDay, t rules.TransactionRow) {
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

func totals(m Month) (expense, income int64, err error) {
	kinds := map[string]rules.Kind{}
	for _, s := range m.Settings.Subcategories {
		kinds[s.ID] = s.Kind
	}
	for _, c := range m.Summary {
		switch kinds[c.SubcategoryID] {
		case rules.KindExpense:
			expense += c.Amount
		case rules.KindIncome:
			income += c.Amount
		default:
			return 0, 0, fmt.Errorf("月彙總的子類別 %s 不在分類中", c.SubcategoryID)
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

func rowsOf(t rules.TransactionRow, n names) ([]HomeRow, error) {
	row := HomeRow{Key: t.ID, TxID: t.ID, Title: t.Item}
	if t.MerchantID != nil && n.merchants[*t.MerchantID] != "" {
		row.Title = n.merchants[*t.MerchantID] + "・" + t.Item
	}
	e, err := rules.DecodeRow(t, n.accounts[t.AccountID].Currency)
	if err != nil {
		return nil, err
	}
	switch e := e.(type) {
	case rules.Transfer:
		return transferRows(t, e, row, n), nil
	case rules.CashCount:
		row.TxID, row.Detail = "", n.accounts[e.PaymentAccountID].Name
		if t.OrigAmount == 0 {
			row.Amount = Money{Text: "差額 0"}
			return []HomeRow{row}, nil
		}
	}
	row.Icon, row.Swatch = n.style(subcategoryOf(t))
	row.Amount, row.HomeNote = entryAmount(t)
	return []HomeRow{row}, nil
}

func (n names) style(subcategoryID string) (icon string, swatch int) {
	s := n.subcategories[subcategoryID]
	return s.Icon, s.Swatch
}

func subcategoryOf(t rules.TransactionRow) string {
	if t.SubcategoryID == nil {
		return ""
	}
	return *t.SubcategoryID
}

func entryAmount(t rules.TransactionRow) (Money, string) {
	if t.OrigCurrency == rules.HomeCurrency {
		return homeAmount(t), ""
	}
	orig := -t.OrigAmount
	if t.Kind == rules.KindIncome {
		orig = t.OrigAmount
	}
	return bySymbol(orig, t.OrigCurrency), homeNote(t, contribution(t))
}

func homeAmount(t rules.TransactionRow) Money {
	if t.PendingFill {
		return Money{Text: Unknown}
	}
	return bySymbol(contribution(t), rules.HomeCurrency)
}

func homeNote(t rules.TransactionRow, amount int64) string {
	if t.PendingFill {
		return rules.HomeCurrency + " " + Unknown
	}
	s := FormatAmount(amount, rules.HomeCurrency)
	if t.IsEstimate {
		s += " " + estimateNote
	}
	return s
}

const estimateNote = "估算"

func transferRows(t rules.TransactionRow, e rules.Transfer, row HomeRow, n names) []HomeRow {
	from, to := n.accounts[e.FromAccountID], n.accounts[e.ToAccountID]
	exchange := from.Currency != to.Currency
	row.Detail, row.Transfer = from.Name+" → "+to.Name, true
	row.Amount = bySymbol(rules.Signed(rules.KindTransfer, e.Amount), from.Currency)
	if exchange && to.Currency != rules.HomeCurrency {
		row.Amount = bySymbol(e.ToAmount, to.Currency)
	}
	if exchange {
		home := e.Amount
		if to.Currency == rules.HomeCurrency {
			home = e.ToAmount
		}
		row.HomeNote = homeNote(t, home)
	}
	switch {
	case row.Title == "" && exchange:
		row.Title = "兌換"
	case row.Title == "":
		row.Title = "轉帳"
	}
	rows := []HomeRow{row}
	if inSummary(t) {
		icon, swatch := n.style(rules.FxGainLossID)
		rows = append(rows, HomeRow{Key: t.ID + "/" + rules.FxGainLossID, TxID: t.ID, Title: n.fxGainLoss, Icon: icon, Swatch: swatch, Amount: homeAmount(t)})
	}
	return rows
}

func contribution(t rules.TransactionRow) int64 {
	if t.Kind == rules.KindIncome {
		return t.SubcatAmount
	}
	return -t.SubcatAmount
}

func inSummary(t rules.TransactionRow) bool {
	return t.Kind != rules.KindTransfer || t.SubcategoryID != nil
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
