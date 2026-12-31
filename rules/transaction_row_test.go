package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

const day = "2026-11-12"

func jpyRate() rules.Rates { return rateOn("JPY", day, 0.2) }

type derived struct {
	account, to, subcat int64
	estimate, pending   bool
}

func derivedOf(r rules.TransactionRow) derived {
	d := derived{account: r.AccountDelta, subcat: r.SubcatAmount, estimate: r.IsEstimate, pending: r.PendingFill}
	if r.ToAccountDelta != nil {
		d.to = *r.ToAccountDelta
	}
	return d
}

func variants() map[string]struct {
	entry rules.Entry
	want  derived
} {
	card := rules.Expense{Date: day, SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 1000 * yen, Currency: "JPY"}
	refund := card
	refund.Amount = -1000 * yen
	taxRefund := rules.Income{Date: day, SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 1000 * yen, Currency: "JPY"}
	epay := card
	epay.PaymentMethod, epay.HomeAmount = rules.MethodEPay, 215*yen
	return map[string]struct {
		entry rules.Entry
		want  derived
	}{
		"台幣支出":         {expense(day, "lunch", "cash", 120*yen), derived{account: -120 * yen, subcat: 120 * yen}},
		"台幣退款是負數支出":    {expense(day, "lunch", "cash", -120*yen), derived{account: 120 * yen, subcat: -120 * yen}},
		"0 元支出":        {expense(day, "lunch", "cash", 0), derived{}},
		"台幣刷卡付外幣是估算":   {card, derived{account: -200 * yen, subcat: 200 * yen, estimate: true}},
		"台幣電子支付付外幣照實記": {epay, derived{account: -215 * yen, subcat: 215 * yen}},
		"已核銷的刷卡付外幣":    {settledBy(card, 215*yen), derived{account: -215 * yen, subcat: 215 * yen}},
		"已核銷的外幣退款":     {settledBy(refund, -198*yen), derived{account: 198 * yen, subcat: -198 * yen}},
		"核銷為 0 元的刷卡":   {settledBy(card, 0), derived{}},
		"已核銷的外幣收入":     {settledBy(taxRefund, 190*yen), derived{account: 190 * yen, subcat: 190 * yen}},
		"外幣帳戶支出":       {rules.Expense{Date: day, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 1000 * yen, Currency: "JPY"}, derived{account: -1000 * yen, subcat: 200 * yen}},
		"台幣收入":         {rules.Income{Date: day, SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 30000 * yen, Currency: "TWD"}, derived{account: 30000 * yen, subcat: 30000 * yen}},
		"台幣帳戶收外幣是估算":   {taxRefund, derived{account: 200 * yen, subcat: 200 * yen, estimate: true}},
		"外幣帳戶收入":       {rules.Income{Date: day, SubcategoryID: "salary", PaymentAccountID: "esun-jpy", Amount: 1000 * yen, Currency: "JPY"}, derived{account: 1000 * yen, subcat: 200 * yen}},
		"同幣別轉帳":        {rules.Transfer{Date: day, FromAccountID: "esun", ToAccountID: "cash", Amount: 3000 * yen}, derived{account: -3000 * yen, to: 3000 * yen}},
		"外幣帳戶之間轉帳":     {rules.Transfer{Date: day, FromAccountID: "esun-jpy", ToAccountID: "cash-jpy", Amount: 1000 * yen}, derived{account: -1000 * yen, to: 1000 * yen}},
		"台幣換日圓的匯兌損失":   {rules.Transfer{Date: day, FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 210 * yen, ToAmount: 1000 * yen}, derived{account: -210 * yen, to: 1000 * yen, subcat: 10 * yen}},
		"日圓換回台幣的匯兌獲利":  {rules.Transfer{Date: day, FromAccountID: "cash-jpy", ToAccountID: "esun", Amount: 1000 * yen, ToAmount: 205 * yen}, derived{account: -1000 * yen, to: 205 * yen, subcat: -5 * yen}},
		"負數兌換":         {rules.Transfer{Date: day, FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: -210 * yen, ToAmount: -1000 * yen}, derived{account: 210 * yen, to: -1000 * yen, subcat: -10 * yen}},
	}
}

func TestEachTransactionVariantIsOneRowWithItsDerivedAmounts(t *testing.T) {
	t.Parallel()
	for name, c := range variants() {
		t.Run(name, func(t *testing.T) {
			_, l := sendInput(t, emptyLedger(t), rules.AssembleInput{Changes: []rules.Change{newTx("tx", c.entry)}, Now: now, Rates: jpyRate()})
			if got := derivedOf(rowOf(t, l, "tx")); got != c.want {
				t.Errorf("衍生欄是 %+v，要 %+v", got, c.want)
			}
		})
	}
}

func TestDecodeRowGivesBackTheEntryOfEveryVariant(t *testing.T) {
	t.Parallel()
	for name, c := range variants() {
		t.Run(name, func(t *testing.T) {
			_, l := sendInput(t, emptyLedger(t), rules.AssembleInput{Changes: []rules.Change{newTx("tx", c.entry)}, Now: now, Rates: jpyRate()})
			row := rowOf(t, l, "tx")
			got, err := rules.DecodeRow(row, testCurrency(row.AccountID))
			if err != nil {
				t.Fatal(err)
			}
			_, again := sendInput(t, emptyLedger(t), rules.AssembleInput{Changes: []rules.Change{newTx("tx", got)}, Now: now, Rates: jpyRate()})
			if second := rowOf(t, again, "tx"); !reflect.DeepEqual(second, row) {
				t.Errorf("還原後再存是 %+v，原本是 %+v", second, row)
			}
		})
	}
}

func TestDecodeRowGivesBackCashCountAndOpeningBalance(t *testing.T) {
	t.Parallel()
	_, l := send(t, emptyLedger(t),
		newTx(rules.OpeningTxID("cash"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1000 * yen}),
		newTx("count", rules.CashCount{Date: day, PaymentAccountID: "cash", ActualAmount: -50 * yen}),
	)
	for id, want := range map[string]rules.Entry{
		rules.OpeningTxID("cash"): rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1000 * yen},
		"count":                   rules.CashCount{Date: day, PaymentAccountID: "cash", ActualAmount: -50 * yen},
	} {
		if got := decoded(t, rowOf(t, l, id)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s 還原是 %+v，要 %+v", id, got, want)
		}
	}
}

func testCurrency(accountID string) string {
	for _, a := range testSettings().PaymentAccounts {
		if a.ID == accountID {
			return a.Currency
		}
	}
	return ""
}
