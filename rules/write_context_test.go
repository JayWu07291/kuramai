package rules_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestAWriteContextGivesTheSameCommitAsTheFullLedger(t *testing.T) {
	full := counted(t)
	edit := rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-05", "lunch", "esun", 200*yen)}
	want, err := full.Assemble(rules.AssembleInput{Changes: []rules.Change{edit}, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	count := rowOf(t, full, "count")
	ctx := rules.WriteContext{
		Targets:         map[string]rules.TransactionRow{"lunch": rowOf(t, full, "lunch")},
		OpeningDates:    map[string]string{"esun": "2026-11-01"},
		BalancesBefore:  map[rules.BalanceKey]int64{{AccountID: "esun", Date: "2026-11-10", ExcludeTxID: "count"}: 900 * yen},
		LaterCashCounts: map[string][]rules.TransactionRow{"esun": {count}},
	}
	got, err := rules.NewLedger(full.Version(), full.Settings()).Assemble(rules.AssembleInput{Changes: []rules.Change{edit}, Now: now, Ctx: ctx})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("用寫入上下文得到 %+v，要 %+v", got.Rows.UpdateTransactions, want.Rows.UpdateTransactions)
	}
}

func TestAWriteContextWithoutANeededBalanceIsAnError(t *testing.T) {
	full := counted(t)
	ctx := rules.WriteContext{
		Targets:         map[string]rules.TransactionRow{"lunch": rowOf(t, full, "lunch")},
		LaterCashCounts: map[string][]rules.TransactionRow{"esun": {rowOf(t, full, "count")}},
	}
	_, err := rules.NewLedger(0, full.Settings()).Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "lunch"}}, Now: now, Ctx: ctx})
	if err == nil {
		t.Fatal("缺少帳上餘額時沒有回傳錯誤")
	}
}

func TestAWriteContextSuppliesTheOpeningDatesAndEarliestTransactions(t *testing.T) {
	l := rules.NewLedger(0, testSettings())
	ctx := rules.WriteContext{OpeningDates: map[string]string{"esun": "2026-11-01"}, EarliestLiveDates: map[string]string{"esun": "2026-11-03"}}
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: "tx", CreatedAt: now, Entry: expense("2026-10-31", "lunch", "esun", yen)}}, Now: now, Ctx: ctx})
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
	ctx.Targets = map[string]rules.TransactionRow{rules.OpeningTxID("esun"): {ID: rules.OpeningTxID("esun"), Kind: rules.KindOpeningBalance, Date: "2026-11-01", AccountID: "esun", OrigCurrency: "TWD"}}
	_, err = l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.EditTransaction{TxID: rules.OpeningTxID("esun"), Entry: rules.OpeningBalance{Date: "2026-11-04", PaymentAccountID: "esun"}}}, Now: now, Ctx: ctx})
	assertInputError(t, err, rules.CodeOpeningAfterTransaction, "")
}

func TestAWriteContextRecountWithoutARateIsRefused(t *testing.T) {
	_, l := send(t, emptyLedger(t), newTx(rules.OpeningTxID("cash-jpy"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash-jpy", Amount: 1000 * yen}))
	_, l = send(t, l, newTx("count", rules.CashCount{Date: day, PaymentAccountID: "cash-jpy", ActualAmount: 900 * yen}))
	ctx := rules.WriteContext{
		OpeningDates:    map[string]string{"cash-jpy": "2026-11-01"},
		BalancesBefore:  map[rules.BalanceKey]int64{{AccountID: "cash-jpy", Date: day, ExcludeTxID: "count"}: 1000 * yen},
		LaterCashCounts: map[string][]rules.TransactionRow{"cash-jpy": {rowOf(t, l, "count")}},
	}
	pay := rules.NewTransaction{TxID: "pay", CreatedAt: now, Entry: rules.Expense{Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 50 * yen, Currency: "JPY"}}
	_, err := rules.NewLedger(0, l.Settings()).Assemble(rules.AssembleInput{Changes: []rules.Change{pay}, Now: now, Rates: rateOn("JPY", "2026-11-05", 0.2), Ctx: ctx})
	var missing *rules.MissingError
	if !errors.As(err, &missing) || len(missing.Items) != 1 || !missing.Items[0].Required || missing.Items[0].Date != day {
		t.Fatalf("錯誤是 %v，要盤點日必要的市場匯率", err)
	}
}

func TestAWriteContextOnlyReadsTargetsItWasGiven(t *testing.T) {
	full := counted(t)
	ctx := rules.WriteContext{OpeningDates: map[string]string{"esun": "2026-11-01"}}
	if _, err := full.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "lunch"}}, Now: now, Ctx: ctx}); err == nil {
		t.Fatal("寫入上下文沒有目標交易時，仍從記憶體帳本找到它")
	}
}
