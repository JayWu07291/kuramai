package screen

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
)

type AccountRow struct {
	ID, Name string
	Balance  string
	Orig     string
}

type Accounts struct {
	Active, Archived []AccountRow
}

func ReadAccounts(ctx context.Context, api API) (Accounts, error) {
	accounts, err := api.PaymentAccounts(ctx)
	if err != nil {
		return Accounts{}, err
	}
	balances, err := api.Balances(ctx)
	if err != nil {
		return Accounts{}, err
	}
	byID := map[string]Balance{}
	for _, b := range balances {
		byID[b.PaymentAccountID] = b
	}
	slices.SortStableFunc(accounts, func(a, b PaymentAccount) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
	var out Accounts
	for _, a := range accounts {
		b := byID[a.ID]
		row := AccountRow{ID: a.ID, Name: a.Name, Balance: FormatAmount(b.Amount, rules.HomeCurrency)}
		if a.Currency != rules.HomeCurrency {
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
	return out, nil
}

func FormatAmount(amount int64, currency string) string {
	sign := ""
	if amount < 0 {
		sign = "-"
		amount = -amount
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
