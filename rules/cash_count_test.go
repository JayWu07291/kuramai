package rules_test

import (
	"errors"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func counted(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := send(t, opened(t, "esun", "2026-11-01"), newTx("lunch", expense("2026-11-05", "lunch", "esun", 100*yen)))
	_, l = send(t, l, newTx("count", rules.CashCount{Date: "2026-11-10", PaymentAccountID: "esun", ActualAmount: 850 * yen}))
	return l
}

func TestEveryAccountButInvestmentCanBeCounted(t *testing.T) {
	t.Parallel()
	for _, account := range []string{"cash", "esun", "easycard", "cash-jpy"} {
		t.Run(account, func(t *testing.T) {
			if err := assemble(emptyLedger(t), newTx("count", rules.CashCount{Date: day, PaymentAccountID: account})); err != nil {
				t.Errorf("盤點被擋下：%v", err)
			}
		})
	}
	err := assemble(emptyLedger(t), newTx("count", rules.CashCount{Date: day, PaymentAccountID: "broker"}))
	assertInputError(t, err, rules.CodeNotCountable, "投資帳戶不能盤點")
}

func TestACashCountRecordsTheDifferenceAsUnrecordedExpense(t *testing.T) {
	t.Parallel()
	row := rowOf(t, counted(t), "count")
	if row.Item != "盤點" || row.SubcategoryID == nil || *row.SubcategoryID != rules.UnrecordedExpenseID || row.AccountDelta != -50*yen || row.SubcatAmount != 50*yen || row.OrigAmount != 50*yen {
		t.Errorf("盤點是 %+v，要記 50 到未記錄的支出", row)
	}
}

func TestEditingATransactionBeforeACountRecomputesTheCount(t *testing.T) {
	t.Parallel()
	c, l := send(t, counted(t), rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-05", "lunch", "esun", 200*yen)})
	if len(c.Rows.UpdateTransactions) != 2 {
		t.Fatalf("更新了 %d 列，要交易和盤點 2 列", len(c.Rows.UpdateTransactions))
	}
	row := rowOf(t, l, "count")
	if row.AccountDelta != 50*yen || row.SubcatAmount != -50*yen {
		t.Errorf("重算後的盤點是 %+v，要溢餘 50", row)
	}
	if got := l.BookBalance("esun"); got != 850*yen {
		t.Errorf("帳上餘額是 %d，要實際金額 850", got)
	}
}

func TestATransactionAfterTheCountDoesNotRecomputeIt(t *testing.T) {
	t.Parallel()
	c, _ := send(t, counted(t), newTx("late", expense("2026-11-11", "lunch", "esun", 30*yen)))
	if len(c.Rows.UpdateTransactions) != 0 {
		t.Errorf("更新了 %+v，要沒有", c.Rows.UpdateTransactions)
	}
}

func TestSameDayCountsAreRecomputedInTheOrderTheyWereMade(t *testing.T) {
	t.Parallel()
	l := counted(t)
	in := rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: "count-2", Entry: rules.CashCount{Date: "2026-11-10", PaymentAccountID: "esun", ActualAmount: 800 * yen}, CreatedAt: now.Add(time.Hour)}}, Now: now}
	_, l = sendInput(t, l, in)
	if row := rowOf(t, l, "count-2"); row.OrigAmount != 50*yen {
		t.Fatalf("第 2 次盤點差額是 %d，要 50", row.OrigAmount)
	}
	c, l := send(t, l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-05", "lunch", "esun", 200*yen)})
	if len(c.Rows.UpdateTransactions) != 2 {
		t.Errorf("更新了 %d 列，要交易和第 1 次盤點", len(c.Rows.UpdateTransactions))
	}
	if first, second := rowOf(t, l, "count"), rowOf(t, l, "count-2"); first.OrigAmount != -50*yen || second.OrigAmount != 50*yen {
		t.Errorf("差額是 %d 和 %d，要 -50 和 50", first.OrigAmount, second.OrigAmount)
	}
}

func TestDeletingATransactionBeforeACountRecomputesTheCount(t *testing.T) {
	t.Parallel()
	_, l := send(t, counted(t), rules.DeleteTransaction{TxID: "lunch"})
	if row := rowOf(t, l, "count"); row.OrigAmount != 150*yen {
		t.Errorf("差額是 %d，要 150", row.OrigAmount)
	}
}

func TestAForeignCountWithoutDifferenceKeepsTheMarketRate(t *testing.T) {
	t.Parallel()
	_, l := send(t, emptyLedger(t), newTx(rules.OpeningTxID("cash-jpy"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash-jpy", Amount: 1000 * yen}))
	_, l = sendInput(t, l, rules.AssembleInput{Changes: []rules.Change{newTx("count", rules.CashCount{Date: day, PaymentAccountID: "cash-jpy", ActualAmount: 1000 * yen})}, Now: now, Rates: jpyRate()})
	row := rowOf(t, l, "count")
	if row.MarketRate == nil || *row.MarketRate != 0.2 || row.SubcategoryID != nil || row.OrigAmount != 0 || row.PendingFill {
		t.Errorf("盤點是 %+v，要差額 0 且保留 0.2", row)
	}
}

func TestRecomputingAForeignCountWithoutARateIsRefused(t *testing.T) {
	t.Parallel()
	_, l := send(t, emptyLedger(t), newTx(rules.OpeningTxID("cash-jpy"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash-jpy", Amount: 1000 * yen}))
	_, l = send(t, l, newTx("count", rules.CashCount{Date: day, PaymentAccountID: "cash-jpy", ActualAmount: 900 * yen}))
	if !rowOf(t, l, "count").PendingFill {
		t.Fatal("沒有匯率的外幣盤點要待補算")
	}
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: "pay", CreatedAt: now, Entry: rules.Expense{Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 50 * yen, Currency: "JPY"}}}, Now: now, Rates: rateOn("JPY", "2026-11-05", 0.2)})
	var missing *rules.MissingError
	if !errors.As(err, &missing) || len(missing.Items) != 1 || !missing.Items[0].Required || missing.Items[0].Date != day {
		t.Fatalf("錯誤是 %v，要盤點日必要的市場匯率", err)
	}
}

func TestMovingACountPastAnotherCountRecomputesBoth(t *testing.T) {
	t.Parallel()
	_, l := send(t, counted(t), newTx("count-2", rules.CashCount{Date: "2026-11-12", PaymentAccountID: "esun", ActualAmount: 800 * yen}))
	_, l = send(t, l, rules.EditTransaction{TxID: "count", Entry: rules.CashCount{Date: "2026-11-15", PaymentAccountID: "esun", ActualAmount: 850 * yen}})
	if second := rowOf(t, l, "count-2"); second.OrigAmount != 100*yen {
		t.Errorf("11/12 的盤點差額是 %d，要 100", second.OrigAmount/yen)
	}
	if moved := rowOf(t, l, "count"); moved.OrigAmount != -50*yen {
		t.Errorf("移到 11/15 的盤點差額是 %d，要 -50", moved.OrigAmount/yen)
	}
	if got := l.BookBalance("esun"); got != 850*yen {
		t.Errorf("帳上餘額是 %d，要 850", got/yen)
	}
}

func TestBookBalanceFromLastCountStartsFromLatestCountBeforePosition(t *testing.T) {
	t.Parallel()
	actual := func(v int64) *int64 { return &v }
	t1 := "2026-11-02T09:00:00Z"
	t2 := "2026-11-02T10:00:00Z"
	entries := []rules.BookEntry{
		{ID: "after", Kind: rules.KindExpense, Date: "2026-11-03", CreatedAt: t1, Delta: -99 * yen},
		{ID: "c-late", Kind: rules.KindCashCount, Date: "2026-11-02", CreatedAt: t2, Delta: -5 * yen, ActualAmount: actual(700 * yen)},
		{ID: "c-b", Kind: rules.KindCashCount, Date: "2026-11-02", CreatedAt: t1, Delta: -10 * yen, ActualAmount: actual(800 * yen)},
		{ID: "c-a", Kind: rules.KindCashCount, Date: "2026-11-02", CreatedAt: t1, Delta: -20 * yen, ActualAmount: actual(850 * yen)},
		{ID: "spend", Kind: rules.KindExpense, Date: "2026-11-02", CreatedAt: t2, Delta: -50 * yen},
		{ID: "open", Kind: rules.KindOpeningBalance, Date: "2026-11-02", CreatedAt: t2, Delta: 1000 * yen},
		{ID: "fake-actual", Kind: rules.KindIncome, Date: "2026-11-02", CreatedAt: t2, Delta: 30 * yen, ActualAmount: actual(9999 * yen)},
		{ID: "nil-actual", Kind: rules.KindCashCount, Date: "2026-11-01", CreatedAt: t1, Delta: -10 * yen},
	}
	cases := []struct {
		name string
		at   rules.TxPosition
		want int64
	}{
		{"沒有先前盤點時從零累加", rules.TxPositionAt("2026-11-02", rules.KindCashCount, t1, "c-a"), 970 * yen},
		{"同時間序號在後會以 c-a 的實際金額為起點", rules.TxPositionAt("2026-11-02", rules.KindCashCount, t1, "c-b"), 850 * yen},
		{"同日稍晚盤點以前一次盤點的實際金額為起點", rules.TxPositionAt("2026-11-02", rules.KindCashCount, t2, "c-late"), 800 * yen},
		{"移往隔日時排除自己並從前一日較早盤點累加隔日支出", rules.TxPositionAt("2026-11-03", rules.KindCashCount, t2, "c-late"), 701 * yen},
		{"忽略無實際金額的盤點與非盤點實際金額", rules.TxPositionAt("2026-11-02", rules.KindCashCount, t1, "c-0"), 970 * yen},
		{"日終位置包含當日全部盤點", rules.DayEndPosition("2026-11-02"), 700 * yen},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rules.BookBalanceFromLastCount(entries, c.at); got != c.want {
				t.Errorf("得到 %d，要 %d", got/yen, c.want/yen)
			}
		})
	}
}

func TestBookBalanceFromLastCountAccumulatesEntriesAfterLastCount(t *testing.T) {
	t.Parallel()
	actual := func(v int64) *int64 { return &v }
	entries := []rules.BookEntry{
		{ID: "open", Kind: rules.KindOpeningBalance, Date: "2026-11-01", CreatedAt: "2026-11-01T00:00:00Z", Delta: 1000 * yen},
		{ID: "c1", Kind: rules.KindCashCount, Date: "2026-11-02", CreatedAt: "2026-11-02T10:00:00Z", Delta: -50 * yen, ActualAmount: actual(900 * yen)},
		{ID: "e1", Kind: rules.KindExpense, Date: "2026-11-03", CreatedAt: "2026-11-03T10:00:00Z", Delta: -40 * yen},
		{ID: "i1", Kind: rules.KindIncome, Date: "2026-11-04", CreatedAt: "2026-11-04T10:00:00Z", Delta: 10 * yen},
		{ID: "c2", Kind: rules.KindCashCount, Date: "2026-11-05", CreatedAt: "2026-11-05T10:00:00Z", Delta: -20 * yen, ActualAmount: actual(850 * yen)},
		{ID: "e2", Kind: rules.KindExpense, Date: "2026-11-05", CreatedAt: "2026-11-05T12:00:00Z", Delta: -15 * yen},
	}
	if got := rules.BookBalanceFromLastCount(entries, rules.DayEndPosition("2026-11-04")); got != 870*yen {
		t.Errorf("11/4 日終帳上餘額得到 %d，要 870", got/yen)
	}
	if got := rules.BookBalanceFromLastCount(entries, rules.TxPositionAt("2026-11-06", rules.KindCashCount, "2026-11-06T00:00:00Z", "c1")); got != 850*yen {
		t.Errorf("c1 移到 11/6 時應排除自己並從 c2 的 850 開始，得到 %d", got/yen)
	}
	if got := rules.BookBalanceFromLastCount(entries, rules.DayEndPosition("2026-11-05")); got != 850*yen {
		t.Errorf("11/5 日終（含同日盤點與較晚 created_at 的支出）應為 850，得到 %d", got/yen)
	}
}
