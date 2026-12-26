package rules_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func mixedLedger(t *testing.T) rules.Ledger {
	t.Helper()
	l := counted(t)
	_, l = sendInput(t, l, rules.AssembleInput{Changes: []rules.Change{
		newTx("ex", rules.Transfer{Date: "2026-11-06", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 210 * yen, ToAmount: 1000 * yen}),
		newTx("card", rules.Expense{Date: "2026-11-06", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 500 * yen, Currency: "JPY"}),
		newTx("pay", rules.Income{Date: "2026-11-07", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 300 * yen, Currency: "TWD"}),
	}, Now: now, Rates: rateOn("JPY", "2026-11-06", 0.2)})
	_, l = send(t, l, rules.DeleteTransaction{TxID: "pay"})
	return l
}

func TestReplayOfAssembledRowsFindsNoDifference(t *testing.T) {
	t.Parallel()
	l := mixedLedger(t)
	replayed, err := rules.Replay(l.Version(), l.Settings(), l.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	if d := rules.Diff(l, replayed); len(d) != 0 {
		t.Errorf("重放和組裝不同：%v", d)
	}
	if got, want := replayed.BookBalance("esun"), l.BookBalance("esun"); got != want {
		t.Errorf("重放的玉山餘額 %d，要 %d", got, want)
	}
}

func TestReplayFindsARowWhoseDerivedAmountWasChanged(t *testing.T) {
	t.Parallel()
	l := mixedLedger(t)
	rows := l.Transactions()
	i := slices.IndexFunc(rows, func(r rules.TransactionRow) bool { return r.ID == "lunch" })
	rows[i].AccountDelta = -999
	replayed, err := rules.Replay(l.Version(), l.Settings(), rows)
	if err != nil {
		t.Fatal(err)
	}
	if d := rules.Diff(l.WithTransactions(rows...), replayed); !slices.Equal(d, []string{"lunch"}) {
		t.Errorf("找到的差異是 %v，要只有 lunch", d)
	}
}

func TestReplayRecomputesTheCountFromTheRowsBeforeIt(t *testing.T) {
	t.Parallel()
	l := mixedLedger(t)
	rows := l.Transactions()
	i := slices.IndexFunc(rows, func(r rules.TransactionRow) bool { return r.ID == "lunch" })
	rows[i].OrigAmount, rows[i].AccountDelta, rows[i].SubcatAmount = 200*yen, -200*yen, 200*yen
	replayed, err := rules.Replay(l.Version(), l.Settings(), rows)
	if err != nil {
		t.Fatal(err)
	}
	if got := replayed.BookBalance("esun"); got != l.BookBalance("esun") {
		t.Errorf("重放後的玉山餘額 %d，盤點後要維持 %d", got, l.BookBalance("esun"))
	}
}

func TestMonthTotalsSplitExpenseAndIncomeBySubcategoryKind(t *testing.T) {
	t.Parallel()
	_, l := send(t, emptyLedger(t),
		newTx("a", expense("2026-11-03", "lunch", "cash", 100*yen)),
		newTx("b", rules.Income{Date: "2026-11-04", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500 * yen, Currency: "TWD"}),
		newTx("c", expense("2026-12-01", "lunch", "cash", 7*yen)),
		newTx("d", rules.Transfer{Date: "2026-11-05", FromAccountID: "esun", ToAccountID: "cash", Amount: 50 * yen}),
	)
	if exp, inc := l.MonthTotals("2026-11"); exp != 100*yen || inc != 500*yen {
		t.Errorf("11 月支出 %d、收入 %d，要 100 和 500", exp, inc)
	}
}
