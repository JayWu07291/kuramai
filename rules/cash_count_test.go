package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

const countID = "count-1"

func countSettings() rules.Settings {
	s := testSettings()
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	return s
}

func openedCash(t *testing.T, amount int64) rules.Ledger {
	t.Helper()
	_, l := send(t, ledgerOf(t, countSettings()), openingOf(twdCash.ID, "2026-10-01", amount, 0))
	return l
}

func cashLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return openedCash(t, 1000)
}

func newCount(date string, actual int64) rules.NewTransaction {
	return rules.NewTransaction{TxID: countID, Entry: rules.CashCount{Date: date, PaymentAccountID: twdCash.ID, ActualAmount: actual}}
}

func counted(t *testing.T, date string, actual int64) rules.Ledger {
	t.Helper()
	_, l := send(t, cashLedger(t), newCount(date, actual))
	return l
}

func recount(date string, actual int64) rules.EditTransaction {
	return rules.EditTransaction{TxID: countID, Entry: rules.CashCount{Date: date, PaymentAccountID: twdCash.ID, ActualAmount: actual}, SeenVersion: 1}
}

func bookBalance(t *testing.T, l rules.Ledger, date string) int64 {
	t.Helper()
	balance, err := l.BookBalance(twdCash.ID, date, "")
	if err != nil {
		t.Fatal(err)
	}
	return balance
}

func TestCashCountShortfallIsUnrecordedCashExpense(t *testing.T) {
	_, l := send(t, cashLedger(t), newCount("2026-10-20", 900))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 100},
		{account: twdCash.ID, amount: -100},
	})
	if got := bookBalance(t, l, "2026-10-20"); got != 900 {
		t.Errorf("盤點後的帳上餘額是 %d，要實際金額 900", got)
	}
}

func TestCashCountSurplusIsNegativeUnrecordedCashExpense(t *testing.T) {
	_, l := send(t, cashLedger(t), newCount("2026-10-20", 1050))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -50},
		{account: twdCash.ID, amount: 50},
	})
}

func TestCashCountWithNoDifferenceIsKeptWithoutPostings(t *testing.T) {
	commit, l := send(t, cashLedger(t), newCount("2026-10-20", 1000))
	if len(commit.Targets) != 1 || commit.Targets[0].TxID != countID || commit.Targets[0].Version != nil {
		t.Errorf("targets 是 %+v，要新增的盤點", commit.Targets)
	}
	if len(commit.Rows.Transactions) != 1 || commit.Rows.Transactions[0].Input == nil {
		t.Errorf("交易列是 %+v，要盤點的 1 列和它的輸入", commit.Rows.Transactions)
	}
	if len(commit.Rows.Postings) != 0 {
		t.Errorf("差額為 0 時沒有分錄，收到 %+v", commit.Rows.Postings)
	}
	if row, ok := l.Transaction(countID); !ok || row.DeletedAt != nil || len(row.Postings) != 0 {
		t.Errorf("記憶體帳本中的盤點是 %+v，要留著、沒有分錄", row)
	}
}

func TestBackfilledCashExpenseRecomputesTheCount(t *testing.T) {
	commit, l := send(t, counted(t, "2026-10-20", 900), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 120)})
	assertCascaded(t, commit, countID)
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -20},
		{account: twdCash.ID, amount: 20},
	})
	if got := bookBalance(t, l, "2026-10-20"); got != 900 {
		t.Errorf("盤點後的帳上餘額是 %d，要實際金額 900", got)
	}
}

func TestRecomputedCountAuditRecordsTheDifference(t *testing.T) {
	commit, _ := send(t, counted(t, "2026-10-20", 900), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 120)})
	assertAudit(t, auditOf(t, commit, countID), map[string][2]string{
		"amount":      {"100", "-20"},
		"bookBalance": {"1000", "880"},
	})
	for _, r := range commit.Rows.AuditLog {
		if r.TxID == countID && r.Reason != "盤點差額重算" {
			t.Errorf("變更列 %s 的原因是 %q，要「盤點差額重算」", r.Field, r.Reason)
		}
	}
}

func TestEditingAnEarlierCashExpenseRecomputesTheCount(t *testing.T) {
	_, l := send(t, cashLedger(t), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 120)})
	_, l = send(t, l, newCount("2026-10-20", 900))
	commit, l := send(t, l, rules.EditTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 300), SeenVersion: 1})
	assertCascaded(t, commit, countID)
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -200},
		{account: twdCash.ID, amount: 200},
	})
	if got := bookBalance(t, l, "2026-10-20"); got != 900 {
		t.Errorf("盤點後的帳上餘額是 %d，要實際金額 900", got)
	}
}

func TestDeletingAnEarlierCashExpenseRecomputesTheCount(t *testing.T) {
	_, l := send(t, cashLedger(t), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 120)})
	_, l = send(t, l, newCount("2026-10-20", 800))
	commit, l := send(t, l, rules.DeleteTransaction{TxID: "lunch-1", SeenVersion: 1})
	assertCascaded(t, commit, countID)
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 200},
		{account: twdCash.ID, amount: -200},
	})
	if got := bookBalance(t, l, "2026-10-20"); got != 800 {
		t.Errorf("盤點後的帳上餘額是 %d，要實際金額 800", got)
	}
}

func TestCountRecomputedToNoDifferenceIsKeptAndRecomputedAgain(t *testing.T) {
	commit, l := send(t, counted(t, "2026-10-20", 900), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 100)})
	assertCascaded(t, commit, countID)
	if row, _ := l.Transaction(countID); row.DeletedAt != nil || len(row.Postings) != 0 {
		t.Errorf("差額變成 0 的盤點要留著、沒有分錄，收到 %+v", row)
	}
	_, l = send(t, l, rules.NewTransaction{TxID: "lunch-2", Entry: expense("2026-10-06", "lunch", twdCash.ID, 30)})
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -30},
		{account: twdCash.ID, amount: 30},
	})
}

func TestSameDayPaymentAndCountGiveTheSameResultInEitherOrder(t *testing.T) {
	lunch := rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-20", "lunch", twdCash.ID, 120)}
	_, paidFirst := send(t, cashLedger(t), lunch)
	_, paidFirst = send(t, paidFirst, newCount("2026-10-20", 800))
	_, countedFirst := send(t, cashLedger(t), newCount("2026-10-20", 800))
	_, countedFirst = send(t, countedFirst, lunch)
	for name, l := range map[string]rules.Ledger{"先記付款": paidFirst, "先記盤點": countedFirst} {
		t.Run(name, func(t *testing.T) {
			assertLedgerPostings(t, l, countID, []posting{
				{subcategory: rules.UnrecordedCashID, amount: 80},
				{account: twdCash.ID, amount: -80},
			})
		})
	}
	if got := rules.Diff(paidFirst, countedFirst); len(got) != 0 {
		t.Errorf("2 種記帳順序結果不同的交易是 %v", got)
	}
}

func TestEarlierExchangeRevaluesAForeignCashCount(t *testing.T) {
	_, l := fxSend(t, propertyLedger(t), nil, rules.NewTransaction{TxID: "ex-cash", Entry: exchangeIn("2027-03-01", 14500*twd, 50000*yen)})
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: countID, Entry: rules.CashCount{Date: "2027-03-05", PaymentAccountID: jpyCash.ID, ActualAmount: 49000 * yen}})
	if got := homeOf(t, l, countID); got != 290*twd {
		t.Fatalf("盤點的台幣金額是 %d，要 290000", got)
	}
	commit, l := fxSend(t, l, nil, rules.NewTransaction{TxID: "ex-bank", Entry: rules.Transfer{
		Date: "2027-02-28", FromAccountID: post.ID, ToAccountID: jpyBank.ID, Amount: 20000 * twd, ToAmount: 50000 * yen,
	}})
	assertCascaded(t, commit, countID)
	if got := homeOf(t, l, countID); got != 345*twd {
		t.Errorf("盤點的台幣金額是 %d，要依新的換匯成本算成 345000", got)
	}
}

func assertCascaded(t *testing.T, commit rules.Commit, txID string) {
	t.Helper()
	for _, target := range commit.Targets {
		if target.TxID == txID {
			t.Fatalf("%s 是目標交易，要是連帶交易", txID)
		}
	}
	for _, r := range commit.Rows.Transactions {
		if r.ID == txID {
			return
		}
	}
	t.Fatalf("送出沒有 %s 的交易列，要有連帶交易", txID)
}

func TestCashCountBookBalanceIncludesRecordedExpenses(t *testing.T) {
	_, l := send(t, openedCash(t, 2000), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 120)})
	_, l = send(t, l, newCount("2026-10-20", 1500))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 380},
		{account: twdCash.ID, amount: -380},
	})
	if got := bookBalance(t, l, "2026-10-20"); got != 1500 {
		t.Errorf("盤點後的帳上餘額是 %d，要 1500", got)
	}
}

func TestCashCountBookBalanceStopsAtTheCountDate(t *testing.T) {
	_, l := send(t, cashLedger(t), rules.NewTransaction{TxID: "later", Entry: expense("2026-10-25", "lunch", twdCash.ID, 300)})
	if got := bookBalance(t, l, "2026-10-20"); got != 1000 {
		t.Errorf("帳上餘額是 %d，要 1000", got)
	}
}

func TestCashCountBookBalanceIncludesEarlierChangesInTheSameCommit(t *testing.T) {
	_, l := send(t, cashLedger(t),
		rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 120)},
		newCount("2026-10-20", 800),
	)
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 80},
		{account: twdCash.ID, amount: -80},
	})
}

func TestCashCountWithAnEmptyWalletIsAllowed(t *testing.T) {
	_, l := send(t, cashLedger(t), newCount("2026-10-20", 0))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 1000},
		{account: twdCash.ID, amount: -1000},
	})
}

func TestCashCountKeepsTheActualAmountOnTheTransaction(t *testing.T) {
	_, l := send(t, cashLedger(t), newCount("2026-10-21", 990))
	row, _ := l.Transaction(countID)
	if row.Kind != "cash_count" || row.Item != "現金盤點" || row.ActualAmount == nil || *row.ActualAmount != 990 || row.PaymentMethod != nil {
		t.Errorf("交易列是 %+v，要種類 cash_count、品項現金盤點、實際金額 990、沒有付款方式", row.TransactionRow)
	}
}

func TestCashCountInputRules(t *testing.T) {
	archived := countSettings()
	archived.PaymentAccounts = append([]rules.PaymentAccount{}, archived.PaymentAccounts...)
	archived.PaymentAccounts[0].Archived = true
	cases := []struct {
		name   string
		ledger rules.Ledger
		count  rules.CashCount
		code   rules.ErrorCode
	}{
		{"銀行帳戶不能做現金盤點", cashLedger(t), rules.CashCount{Date: "2026-10-20", PaymentAccountID: twdBank.ID, ActualAmount: 100}, rules.CodeNotCashAccount},
		{"封存的現金帳戶不能做現金盤點", ledgerOf(t, archived), rules.CashCount{Date: "2026-10-20", PaymentAccountID: twdCash.ID, ActualAmount: 900}, rules.CodeArchivedAccount},
		{"找不到帳戶", cashLedger(t), rules.CashCount{Date: "2026-10-20", PaymentAccountID: "no-such", ActualAmount: 100}, rules.CodeInvalidPaymentAccount},
		{"盤點日早於開帳日", cashLedger(t), rules.CashCount{Date: "2026-09-30", PaymentAccountID: twdCash.ID, ActualAmount: 1000}, rules.CodeBeforeOpeningDate},
		{"實際金額是負的", cashLedger(t), rules.CashCount{Date: "2026-10-20", PaymentAccountID: twdCash.ID, ActualAmount: -1}, rules.CodeInvalidAmount},
		{"盤點日不存在", cashLedger(t), rules.CashCount{Date: "2026-02-30", PaymentAccountID: twdCash.ID, ActualAmount: 100}, rules.CodeInvalidDate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := assemble(c.ledger, rules.NewTransaction{TxID: countID, Entry: c.count})
			assertInputError(t, err, c.code, "")
		})
	}
}

func TestCashCountWithoutTheAccountsTransactionsIsMissing(t *testing.T) {
	s := countSettings()
	l, err := rules.NewLedger(0, s).WithCurrency(0, "JPY", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertMissing(t, assemble(l, newCount("2026-10-20", 900)), rules.MissingItem{Kind: rules.MissingAccount, ID: twdCash.ID})
}

func TestRecountRecomputesTheDifferenceWithoutItself(t *testing.T) {
	commit, l := send(t, counted(t, "2026-11-05", 900), recount("2026-11-05", 950))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 50},
		{account: twdCash.ID, amount: -50},
	})
	assertAudit(t, auditOf(t, commit, countID), map[string][2]string{
		"actualAmount": {"900", "950"},
		"amount":       {"100", "50"},
	})
	if *commit.Targets[0].Version != 1 {
		t.Errorf("目標交易的版本是 %d，要讀取時的 1", *commit.Targets[0].Version)
	}
	if got := bookBalance(t, l, "2026-11-05"); got != 950 {
		t.Errorf("重新盤點後的帳上餘額是 %d，要 950", got)
	}
}

func TestRecountOnAnotherDateMovesTheDifferenceToThatMonth(t *testing.T) {
	_, l := send(t, counted(t, "2026-11-07", 900), rules.NewTransaction{TxID: "dec", Entry: expense("2026-12-02", "lunch", twdCash.ID, 300)})
	_, l = send(t, l, recount("2026-12-03", 900))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -200},
		{account: twdCash.ID, amount: 200},
	})
}

func TestRecountWithNoDifferenceKeepsTheCountWithoutPostings(t *testing.T) {
	commit, l := send(t, counted(t, "2026-11-09", 900), recount("2026-11-09", 1000))
	if row, _ := l.Transaction(countID); row.DeletedAt != nil || len(row.Postings) != 0 {
		t.Errorf("盤點要留著、沒有分錄，收到 %+v", row)
	}
	if len(commit.Rows.Transactions) != 1 || commit.Rows.Transactions[0].DeletedAt != nil {
		t.Errorf("交易列是 %+v，要修改的盤點", commit.Rows.Transactions)
	}
	if got := bookBalance(t, l, "2026-11-09"); got != 1000 {
		t.Errorf("盤點後的帳上餘額是 %d，要 1000", got)
	}
}

func TestRecountBeforeTheOpeningDateIsRejected(t *testing.T) {
	err := assemble(counted(t, "2026-11-08", 900), recount("2026-09-30", 900))
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

func TestRecountCannotMoveToAnotherCashAccount(t *testing.T) {
	err := assemble(counted(t, "2026-11-08", 900),
		rules.EditTransaction{TxID: countID, Entry: rules.CashCount{Date: "2026-11-08", PaymentAccountID: jpyCash.ID, ActualAmount: 900}, SeenVersion: 1})
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "現金盤點不能換到別的現金帳戶")
}

func TestCashCountCannotBeEditedAsAnotherKind(t *testing.T) {
	err := assemble(counted(t, "2026-11-13", 900),
		rules.EditTransaction{TxID: countID, Entry: expense("2026-11-13", "lunch", twdCash.ID, 50), SeenVersion: 1})
	assertInputError(t, err, rules.CodeKindChanged, "")
	_, l := send(t, cashLedger(t), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-11-14", "lunch", twdCash.ID, 50)})
	err = assemble(l, rules.EditTransaction{TxID: "lunch-1", Entry: rules.CashCount{Date: "2026-11-14", PaymentAccountID: twdCash.ID, ActualAmount: 900}, SeenVersion: 1})
	assertInputError(t, err, rules.CodeKindChanged, "")
}
