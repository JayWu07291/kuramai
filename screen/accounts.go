package screen

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func newAccountsState() AccountsState {
	return AccountsState{
		Accounts:      ui.NewSignalFunc(Accounts{}, nil),
		AccountForm:   ui.NewSignal[*AccountForm](nil),
		OpeningForm:   ui.NewSignal[*OpeningForm](nil),
		CashCount:     ui.NewSignal[*CashCountForm](nil),
		SellForm:      ui.NewSignal[*SellForm](nil),
		AccountDetail: ui.NewSignal[*view.AccountDetailData](nil),
		AccountPage:   ui.NewSignal[*AccountPage](nil),
		accountsData:  ui.NewSignalFunc(view.AccountsData{}, nil),
		ratesVer:      ui.NewSignal(0),
		accountPageID: ui.NewSignal(""),
	}
}

type AccountRow struct {
	ID, Name string
	Kind     rules.AccountKind
	Amount   string
	Sub      string
	Note     string
}

type AccountGroup struct {
	Label string
	Rows  []AccountRow
}

type Accounts struct {
	Ready    bool
	Groups   []AccountGroup
	Archived []AccountRow
	Error    string
}

var accountGroupLabels = []string{"現金和銀行", "外幣", "電子票證", "投資"}

type todayRates struct {
	known map[string]rules.Rate
	asked map[string]bool
}

func BuildAccounts(data view.AccountsData, rates map[string]rules.Rate) Accounts {
	out := Accounts{Ready: true}
	names := map[string]string{}
	for _, s := range allSummaries(data) {
		names[s.Account.ID] = s.Account.Name
	}
	for i, group := range activeGroups(data) {
		if len(group) == 0 {
			continue
		}
		g := AccountGroup{Label: accountGroupLabels[i]}
		for _, s := range sortedSummaries(group) {
			g.Rows = append(g.Rows, accountRow(s, rates, names))
		}
		out.Groups = append(out.Groups, g)
	}
	for _, s := range sortedSummaries(data.Archived) {
		out.Archived = append(out.Archived, accountRow(s, rates, names))
	}
	return out
}

func sortedSummaries(list []view.AccountSummary) []view.AccountSummary {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b view.AccountSummary) int {
		return cmp.Or(cmp.Compare(a.Account.SortOrder, b.Account.SortOrder), cmp.Compare(a.Account.ID, b.Account.ID))
	})
	return list
}

func accountRow(s view.AccountSummary, rates map[string]rules.Rate, names map[string]string) AccountRow {
	a := s.Account
	row := AccountRow{ID: a.ID, Name: a.Name, Kind: a.Kind, Amount: FormatAmount(s.Balance, a.Currency)}
	switch {
	case a.Kind == rules.AccountInvestment:
		row.Sub, row.Note = "成本", "交割帳戶 "+names[a.SettlementAccountID]
	case a.Currency != rules.HomeCurrency:
		row.Sub = aboutHome(s.Balance, a.Currency, rates)
	}
	return row
}

func aboutHome(amount int64, currency string, rates map[string]rules.Rate) string {
	rate, ok := rates[currency]
	if !ok {
		return ""
	}
	return "約 NT$" + formatNumber(wholeUnits(rules.MulRate(amount, rate)))
}

func wholeUnits(amount int64) int64 {
	half := int64(rules.AmountScale / 2)
	if amount < 0 {
		return -wholeUnits(-amount)
	}
	return (amount + half) / rules.AmountScale * rules.AmountScale
}

func activeGroups(data view.AccountsData) [][]view.AccountSummary {
	return [][]view.AccountSummary{data.CashAndBank, data.Foreign, data.ICCard, data.Investment}
}

func allSummaries(data view.AccountsData) []view.AccountSummary {
	return slices.Concat(append(activeGroups(data), data.Archived)...)
}

func formatNumber(amount int64) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	s := sign + groupThousands(strconv.FormatInt(amount/rules.AmountScale, 10))
	if frac := amount % rules.AmountScale; frac != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%03d", frac), "0")
	}
	return s
}

func groupThousands(digits string) string {
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func formatRate(rate rules.Rate) string {
	s := strconv.FormatFloat(float64(rate), 'f', 4, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
