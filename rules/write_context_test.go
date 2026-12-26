package rules_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestAWriteContextGivesTheSameCommitAsTheFullLedger(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	l := rules.NewLedger(0, testSettings())
	ctx := rules.WriteContext{OpeningDates: map[string]string{"esun": "2026-11-01"}, EarliestLiveDates: map[string]string{"esun": "2026-11-03"}}
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: "tx", CreatedAt: now, Entry: expense("2026-10-31", "lunch", "esun", yen)}}, Now: now, Ctx: ctx})
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
	ctx.Targets = map[string]rules.TransactionRow{rules.OpeningTxID("esun"): {ID: rules.OpeningTxID("esun"), Kind: rules.KindOpeningBalance, Date: "2026-11-01", AccountID: "esun", OrigCurrency: "TWD"}}
	_, err = l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.EditTransaction{TxID: rules.OpeningTxID("esun"), Entry: rules.OpeningBalance{Date: "2026-11-04", PaymentAccountID: "esun"}}}, Now: now, Ctx: ctx})
	assertInputError(t, err, rules.CodeOpeningAfterTransaction, "")
}

func TestAWriteContextRecountWithoutARateIsRefused(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	full := counted(t)
	ctx := rules.WriteContext{OpeningDates: map[string]string{"esun": "2026-11-01"}}
	if _, err := full.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "lunch"}}, Now: now, Ctx: ctx}); err == nil {
		t.Fatal("寫入上下文沒有目標交易時，仍從記憶體帳本找到它")
	}
}

func TestTxPositionOrdersByDateKindRankCreatedAtAndID(t *testing.T) {
	t.Parallel()
	ordered := []rules.TxPosition{
		rules.TxPositionOf(rules.TransactionRow{ID: "prev-count", Kind: rules.KindCashCount, Date: "2026-11-01", CreatedAt: "2026-11-01T23:00:00Z"}),
		rules.TxPositionOf(rules.TransactionRow{ID: "open", Kind: rules.KindOpeningBalance, Date: "2026-11-02", CreatedAt: "2026-11-02T12:00:00Z"}),
		rules.TxPositionOf(rules.TransactionRow{ID: "tx-a", Kind: rules.KindExpense, Date: "2026-11-02", CreatedAt: "2026-11-02T09:00:00Z"}),
		rules.TxPositionOf(rules.TransactionRow{ID: "tx-b", Kind: rules.KindIncome, Date: "2026-11-02", CreatedAt: "2026-11-02T09:00:00Z"}),
		rules.TxPositionAt("2026-11-02", rules.KindTransfer, "2026-11-02T10:00:00Z", "tx-0"),
		rules.TxPositionAt("2026-11-02", rules.KindCashCount, "2026-11-02T08:00:00Z", "c-1"),
		rules.TxPositionAt("2026-11-02", rules.KindCashCount, "2026-11-02T08:00:00Z", "c-2"),
		rules.DayEndPosition("2026-11-02"),
		rules.TxPositionOf(rules.TransactionRow{ID: "next", Kind: rules.KindExpense, Date: "2026-11-03", CreatedAt: "2026-11-03T00:00:00Z"}),
	}
	for i := range ordered {
		if ordered[i].Compare(ordered[i]) != 0 || ordered[i].Before(ordered[i]) {
			t.Errorf("位置 %d 與自己比較應相等：%v", i, ordered[i])
		}
		for j := i + 1; j < len(ordered); j++ {
			if !ordered[i].Before(ordered[j]) || ordered[i].Compare(ordered[j]) >= 0 {
				t.Errorf("位置 %d (%+v) 應排在位置 %d (%+v) 之前", i, ordered[i], j, ordered[j])
			}
			if ordered[j].Before(ordered[i]) || ordered[j].Compare(ordered[i]) <= 0 {
				t.Errorf("位置 %d (%+v) 應排在位置 %d (%+v) 之後", j, ordered[j], i, ordered[i])
			}
		}
	}
	if rules.KindRank(rules.KindOpeningBalance) >= rules.KindRank(rules.KindExpense) ||
		rules.KindRank(rules.KindExpense) != rules.KindRank(rules.KindIncome) ||
		rules.KindRank(rules.KindExpense) != rules.KindRank(rules.KindTransfer) ||
		rules.KindRank(rules.KindExpense) >= rules.KindRank(rules.KindCashCount) {
		t.Errorf("交易種類排序權重異常：opening=%d expense=%d income=%d transfer=%d count=%d",
			rules.KindRank(rules.KindOpeningBalance), rules.KindRank(rules.KindExpense),
			rules.KindRank(rules.KindIncome), rules.KindRank(rules.KindTransfer), rules.KindRank(rules.KindCashCount))
	}
}

func TestDeltaBeforeComputesLiveNetChangeStrictlyBeforeCutoff(t *testing.T) {
	t.Parallel()
	at := rules.TxPositionAt("2026-11-05", rules.KindCashCount, "2026-11-05T12:00:00Z", "c1")
	del := "2026-11-05T13:00:00Z"
	oldRow := rules.TransactionRow{ID: "t1", Kind: rules.KindExpense, Date: "2026-11-04", AccountID: "cash", AccountDelta: -100, CreatedAt: "2026-11-04T09:00:00Z"}
	newRow := rules.TransactionRow{ID: "t1", Kind: rules.KindExpense, Date: "2026-11-04", AccountID: "cash", AccountDelta: -150, CreatedAt: "2026-11-04T09:00:00Z"}
	if got := rules.DeltaBefore(&oldRow, newRow, "cash", at); got != -50 {
		t.Errorf("修改盤點前支出得到差額 %d，要 -50", got)
	}
	deleted := newRow
	deleted.DeletedAt = &del
	if got := rules.DeltaBefore(&oldRow, deleted, "cash", at); got != 100 {
		t.Errorf("軟刪除盤點前支出得到差額 %d，要 100", got)
	}
	movedAfter := newRow
	movedAfter.Date = "2026-11-06"
	if got := rules.DeltaBefore(&oldRow, movedAfter, "cash", at); got != 100 {
		t.Errorf("移到盤點後得到差額 %d，要 100", got)
	}
}
