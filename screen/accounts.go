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
	IsCash   bool
	Balance  string
	Orig     string
	FxCost   string
	Opening  string
}

type Accounts struct {
	Active, Archived []AccountRow
	QueuedNote       string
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
		row := AccountRow{ID: a.ID, Name: a.Name, IsCash: a.IsCash, Balance: Unknown}
		if a.Currency == rules.HomeCurrency {
			row.Opening = openingText(a, read.Openings)
		}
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

const noOpening = "還沒設定期初餘額"

func openingText(a rules.PaymentAccount, openings map[string]syncer.Opening) string {
	if openings == nil {
		return Unknown
	}
	o, ok := openings[a.ID]
	switch {
	case !ok:
		return noOpening
	case a.Currency == rules.HomeCurrency:
		return "期初 " + FormatAmount(o.Amount, rules.HomeCurrency) + "・" + o.Date
	}
	return "期初 " + FormatAmount(o.OrigAmount, a.Currency) + "・台幣成本 " + FormatAmount(o.Amount, rules.HomeCurrency) + "・" + o.Date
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
	rate, exchanged := pool.Rate()
	switch {
	case !calculated:
		row.Balance = Unknown
	case exchanged:
		row.Balance = FormatAmount(pool.CostOf(orig), rules.HomeCurrency)
		row.FxCost = "換匯成本 " + formatRate(rate)
	case orig == 0:
		row.Balance = FormatAmount(0, rules.HomeCurrency)
		row.FxCost = "還沒換匯"
	default:
		row.FxCost = "沒有換匯成本"
	}
}

const shownRateScale = 10000

func formatRate(rate int64) string {
	const hidden = rules.RateScale / shownRateScale
	shown := (rate + hidden/2) / hidden
	s := fmt.Sprintf("%d.%04d", shown/shownRateScale, shown%shownRateScale)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
