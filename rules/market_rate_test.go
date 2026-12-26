package rules_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func cardYen(amount int64) rules.Expense {
	return rules.Expense{Date: day, SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: amount, Currency: "JPY"}
}

func TestAForeignTransactionWithoutARateAsksForItAsOptional(t *testing.T) {
	t.Parallel()
	_, err := emptyLedger(t).Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: "tx", Entry: cardYen(1000 * yen), CreatedAt: now}}, Now: now})
	var missing *rules.MissingError
	if !errors.As(err, &missing) || !reflect.DeepEqual(missing.Items, []rules.MissingItem{{Kind: rules.MissingMarketRate, ID: "JPY", Date: day}}) {
		t.Fatalf("錯誤是 %v，要可省略的 JPY %s 市場匯率", err, day)
	}
}

func TestAnUnavailableRateLeavesTheTransactionPendingFill(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]rules.Entry{
		"台幣刷卡付外幣": cardYen(1000 * yen),
		"外幣帳戶支出":  rules.Expense{Date: day, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 1000 * yen, Currency: "JPY"},
		"兌換":      rules.Transfer{Date: day, FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 210 * yen, ToAmount: 1000 * yen},
	} {
		t.Run(name, func(t *testing.T) {
			row := sentTransaction(t, emptyLedger(t), "tx", e)
			if !row.PendingFill || row.MarketRate != nil || row.SubcatAmount != 0 {
				t.Errorf("交易是 %+v，要待補算、沒有市場匯率、台幣金額 0", row)
			}
		})
	}
}

func TestEPayFromATwdBankIsNotPendingWithoutARate(t *testing.T) {
	t.Parallel()
	e := cardYen(1000 * yen)
	e.PaymentMethod, e.HomeAmount = rules.MethodEPay, 215*yen
	if row := sentTransaction(t, emptyLedger(t), "tx", e); row.PendingFill || row.IsEstimate || row.SubcatAmount != 215*yen {
		t.Errorf("電子支付是 %+v，要不待補算、不是估算、台幣 215", row)
	}
}

func TestFillEstimateUsesTheCallersRate(t *testing.T) {
	t.Parallel()
	_, l := send(t, emptyLedger(t), newTx("tx", cardYen(1000*yen)))
	c, l := sendInput(t, l, rules.AssembleInput{Changes: []rules.Change{rules.FillEstimate{TxID: "tx"}}, Now: now, Rates: jpyRate()})
	row := rowOf(t, l, "tx")
	if len(c.Rows.UpdateTransactions) != 1 || row.PendingFill || row.AccountDelta != -200*yen || *row.MarketRate != 0.2 {
		t.Errorf("補算後是 %+v", row)
	}
}

func TestFillEstimateNeedsTheRate(t *testing.T) {
	t.Parallel()
	_, l := send(t, emptyLedger(t), newTx("tx", cardYen(1000*yen)))
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.FillEstimate{TxID: "tx"}}, Now: now})
	var missing *rules.MissingError
	if !errors.As(err, &missing) || !missing.Items[0].Required {
		t.Fatalf("錯誤是 %v，要必要的市場匯率", err)
	}
	_, err = l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.FillEstimate{TxID: "tx"}}, Now: now, Rates: rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: day}}}})
	assertInputError(t, err, rules.CodeMarketRateUnavailable, "")
}

func TestEditingKeepsTheStoredRateUnlessTheDateChanges(t *testing.T) {
	t.Parallel()
	_, l := sendInput(t, emptyLedger(t), rules.AssembleInput{Changes: []rules.Change{newTx("tx", cardYen(1000*yen))}, Now: now, Rates: jpyRate()})
	e := cardYen(2000 * yen)
	e.Note = "改備註"
	_, l = sendInput(t, l, rules.AssembleInput{Changes: []rules.Change{rules.EditTransaction{TxID: "tx", Entry: e}}, Now: now, Rates: rateOn("JPY", day, 0.3)})
	if row := rowOf(t, l, "tx"); *row.MarketRate != 0.2 || row.AccountDelta != -400*yen {
		t.Errorf("改金額後是 %+v，要沿用 0.2", row)
	}
	e.Date = "2026-11-13"
	_, l = sendInput(t, l, rules.AssembleInput{Changes: []rules.Change{rules.EditTransaction{TxID: "tx", Entry: e}}, Now: now, Rates: rateOn("JPY", "2026-11-13", 0.3)})
	if row := rowOf(t, l, "tx"); *row.MarketRate != 0.3 || row.AccountDelta != -600*yen {
		t.Errorf("改交易日後是 %+v，要換成 0.3", row)
	}
}

func TestForeignTransactionsDoNotChangeOtherForeignTransactions(t *testing.T) {
	t.Parallel()
	_, l := sendInput(t, emptyLedger(t), rules.AssembleInput{Changes: []rules.Change{
		newTx("ex", rules.Transfer{Date: day, FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 210 * yen, ToAmount: 1000 * yen}),
		newTx("pay", rules.Expense{Date: day, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 500 * yen, Currency: "JPY"}),
	}, Now: now, Rates: jpyRate()})
	c, _ := sendInput(t, l, rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "ex"}}, Now: now})
	if len(c.Rows.UpdateTransactions) != 1 || c.Rows.UpdateTransactions[0].ID != "ex" {
		t.Errorf("刪除兌換時改了 %+v，要只有兌換本身", c.Rows.UpdateTransactions)
	}
}

func TestExchangeRejectsTwoForeignAccountsAndAZeroToAmount(t *testing.T) {
	t.Parallel()
	err := assemble(emptyLedger(t), newTx("tx", rules.Transfer{Date: day, FromAccountID: "cash-jpy", ToAccountID: "cash-usd", Amount: 1000 * yen, ToAmount: 7 * yen}))
	assertInputError(t, err, rules.CodeCurrencyMismatch, "")
	err = assemble(emptyLedger(t), newTx("tx", rules.Transfer{Date: day, FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 210 * yen}))
	assertInputError(t, err, rules.CodeInvalidToAmount, "")
}

func TestExchangeGainLossCountsInMonthlyExpense(t *testing.T) {
	t.Parallel()
	_, l := sendInput(t, emptyLedger(t), rules.AssembleInput{Changes: []rules.Change{
		newTx("ex", rules.Transfer{Date: day, FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 210 * yen, ToAmount: 1000 * yen}),
		newTx("lunch", expense(day, "lunch", "cash", 100*yen)),
	}, Now: now, Rates: jpyRate()})
	if exp, inc := l.MonthTotals("2026-11"); exp != 110*yen || inc != 0 {
		t.Errorf("月支出 %d、月收入 %d，要 110 和 0", exp, inc)
	}
}
