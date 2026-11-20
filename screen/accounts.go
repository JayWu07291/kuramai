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

// AccountRow 是帳戶頁的 1 列。Balance 是台幣餘額；外幣帳戶另有 Orig，是原幣餘額，台幣帳戶是空字串。
type AccountRow struct {
	ID, Name string
	Currency string
	Balance  string
	Orig     string
}

// Accounts 是帳戶頁的內容，依付款帳戶的順序。封存的帳戶另列。
type Accounts struct {
	Active, Archived []AccountRow
}

// ReadAccounts 讀付款帳戶和餘額，組成帳戶頁的內容。沒有餘額的帳戶是 0。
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
		row := AccountRow{ID: a.ID, Name: a.Name, Currency: a.Currency, Balance: FormatAmount(b.Amount, rules.HomeCurrency)}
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

// FormatAmount 把儲存的金額寫成「幣別 金額」，例如「TWD -14,500」「JPY 49,000」「USD 10.50」。
// 台幣的單位是元；外幣是百分之一單位（rules/fx.go），小數位照金額框（rules.DecimalsOf）。
// 日圓的金額不是 100 的倍數時（不該發生）仍顯示 2 位小數，不吃掉零頭。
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
