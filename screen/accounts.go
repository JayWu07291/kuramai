package screen

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type AccountRow struct {
	ID, Name string
	Icon     string
	Kind     rules.AccountKind
	Balance  string
	Orig     string
	Opening  string
}

type Accounts struct {
	Ready            bool
	Active, Archived []AccountRow
}

func BuildAccounts(data view.AccountsData) Accounts {
	out := Accounts{Ready: true}
	for _, group := range activeGroups(data) {
		for _, s := range sortedSummaries(group) {
			out.Active = append(out.Active, accountRow(s))
		}
	}
	for _, s := range sortedSummaries(data.Archived) {
		out.Archived = append(out.Archived, accountRow(s))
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

func accountRow(s view.AccountSummary) AccountRow {
	a := s.Account
	row := AccountRow{ID: a.ID, Name: a.Name, Icon: cmp.Or(a.Icon, defaultIcon(a.Kind)), Kind: a.Kind, Balance: FormatAmount(s.Balance, a.Currency)}
	if a.Currency == rules.HomeCurrency {
		row.Opening = openingText(s)
	} else {
		row.Orig = row.Balance
	}
	return row
}

const noOpening = "還沒設定期初餘額"

func openingText(s view.AccountSummary) string {
	if s.OpeningDate == "" {
		return noOpening
	}
	return "開帳日 " + s.OpeningDate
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
