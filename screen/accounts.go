package screen

import (
	"cmp"
	"fmt"
	"math/big"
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
	FxCost   string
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
		b, found := byID[a.ID]
		if found {
			row.Balance = FormatAmount(b.Amount, rules.HomeCurrency)
		}
		if found && a.Currency != rules.HomeCurrency {
			foreignRow(&row, a.Currency, b, read.FxPools)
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

func foreignRow(row *AccountRow, currency string, b syncer.AccountBalance, pools map[string]rules.FxPool) {
	var orig int64
	if b.OrigAmount != nil {
		orig = *b.OrigAmount
	}
	row.Orig = FormatAmount(orig, currency)
	pool, calculated := pools[currency]
	switch {
	case !calculated:
		row.Balance = Unknown
	case pool.Balance > 0:
		row.Balance = FormatAmount(mulDivRound(orig, pool.Cost, pool.Balance), rules.HomeCurrency)
		row.FxCost = "換匯成本 " + formatRate(mulDivRound(pool.Cost, 100*rateScale, pool.Balance))
	case orig == 0:
		row.Balance = FormatAmount(0, rules.HomeCurrency)
		row.FxCost = "還沒換匯"
	default:
		row.FxCost = "沒有換匯成本"
	}
}

const rateDecimals = 4

const rateScale = 10000

func formatRate(scaled int64) string {
	s := fmt.Sprintf("%d.%0*d", scaled/rateScale, rateDecimals, scaled%rateScale)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

func mulDivRound(a, b, c int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	if new(big.Int).Abs(new(big.Int).Lsh(r, 1)).Cmp(new(big.Int).Abs(d)) >= 0 {
		if n.Sign()*d.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q.Int64()
}
