package screen

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type AccountRow struct {
	ID, Name string
	Balance  string
	Orig     string
}

type Accounts struct {
	Active, Archived []AccountRow
}

func BuildAccounts(read syncer.Accounts) Accounts {
	byID := map[string]syncer.AccountBalance{}
	for _, b := range read.Balances {
		byID[b.PaymentAccountID] = b
	}
	accounts := slices.Clone(read.PaymentAccounts)
	slices.SortStableFunc(accounts, func(a, b rules.PaymentAccount) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
	var out Accounts
	for _, a := range accounts {
		row := AccountRow{ID: a.ID, Name: a.Name, Balance: Unknown}
		b, read := byID[a.ID]
		if read {
			row.Balance = FormatAmount(b.Amount, rules.HomeCurrency)
		}
		if read && a.Currency != rules.HomeCurrency {
			var orig int64
			if b.OrigAmount != nil {
				orig = *b.OrigAmount
			}
			row.Orig = FormatAmount(orig, a.Currency)
		}
		if a.Archived {
			out.Archived = append(out.Archived, row)
		} else {
			out.Active = append(out.Active, row)
		}
	}
	return out
}

func FormatAmount(amount int64, currency string) string {
	return formatAmount(amount, currency, "")
}

func FormatSigned(amount int64, currency string) string {
	return formatAmount(amount, currency, "+")
}

func formatAmount(amount int64, currency, plus string) string {
	sign := ""
	switch {
	case amount < 0:
		sign = "-"
		amount = -amount
	case amount > 0:
		sign = plus
	}
	whole, frac := amount, int64(0)
	if currency != rules.HomeCurrency {
		whole, frac = amount/100, amount%100
	}
	s := groupThousands(strconv.FormatInt(whole, 10))
	if currency != rules.HomeCurrency && (rules.DecimalsOf(currency) > 0 || frac != 0) {
		s += fmt.Sprintf(".%02d", frac)
	}
	return currency + " " + sign + s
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
