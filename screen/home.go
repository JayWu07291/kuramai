package screen

import (
	"errors"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func newHomeState(month string) HomeState {
	return HomeState{
		Month:          ui.NewSignal(month),
		Home:           ui.NewSignalFunc(Home{}, nil),
		Calendar:       ui.NewSignalFunc(view.CalendarMonthData{}, nil),
		Search:         ui.NewSignalFunc(SearchResults{}, nil),
		SearchOpen:     ui.NewSignal(false),
		SearchQuery:    ui.NewSignal(""),
		Streak:         ui.NewSignal(view.StreakInfo{}),
		RingMode:       ui.NewSignal(RingBalance),
		CalendarOpen:   ui.NewSignal(false),
		PickedDay:      ui.NewSignal(""),
		streakReceived: ui.NewSignal(false),
	}
}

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
	DeleteID, Of  string
	Title, Detail string
	Icon          string
	Swatch        int
	Transfer      bool
	Recurring     bool
	Opening       bool
	Amount        Money
	HomeNote      string
}

type HomeDay struct {
	Date, Label string
	Net         int64
	Total       *Money
	Rows        []HomeRow
}

type Home struct {
	Ready                    bool
	Error                    string
	Expense, Income, Balance Money
	Days                     []HomeDay
}

var errMissingSubcategory = errors.New("有交易的子類別不在分類中，這個月的金額先不顯示")

func BuildHome(data view.HomeMonthData, s rules.Settings) (Home, error) {
	if data.MissingSub {
		return Home{}, errMissingSubcategory
	}
	h := Home{Ready: true, Expense: tonedBySymbol(-data.Expense), Income: tonedBySymbol(data.Income), Balance: tonedBySymbol(data.Net)}
	names := namesOf(s)
	for _, d := range data.Days {
		day := HomeDay{Date: d.Date, Label: dayLabel(d.Date), Net: d.NetAmount}
		for _, tv := range d.Transactions {
			t := tv.Row
			if t.Kind == rules.KindOpeningBalance {
				continue
			}
			rows, err := rowsOf(t, names)
			if err != nil {
				return Home{}, err
			}
			day.Rows = append(day.Rows, rows...)
			if inSummary(t) && day.Total == nil {
				total := tonedBySymbol(d.NetAmount)
				day.Total = &total
			}
		}
		h.Days = append(h.Days, day)
	}
	return h, nil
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
	row := HomeRow{Key: t.ID, TxID: t.ID, DeleteID: t.ID, Of: t.ID, Title: t.Item, Recurring: t.RecurringID != nil}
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
		return convertedHome + Unknown
	}
	return FormatConverted(amount, t.IsEstimate)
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
		rows = append(rows, HomeRow{Key: t.ID + "/" + rules.FxGainLossID, Of: t.ID, Title: n.fxGainLoss, Icon: icon, Swatch: swatch, Amount: homeAmount(t)})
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
	return Money{Text: FormatAmount(amount, currency)}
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
