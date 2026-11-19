package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 現金盤點（GLOSSARY「現金盤點」），移植自舊的 worker/test/cash-count.test.ts。
// 舊測試的帳戶都先記一筆期初餘額 1000，帳上餘額才有東西可比；這裡也一樣。

const countID = "count-1"

// countSettings 是測試的設定，加上系統子類別「未記錄的現金支出」。
func countSettings() rules.Settings {
	s := testSettings()
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	return s
}

// openedCash 是現金帳戶在 2026-10-01 開帳、期初餘額 amount 的記憶體帳本。
func openedCash(t *testing.T, amount int64) rules.Ledger {
	t.Helper()
	_, l := send(t, ledgerOf(t, countSettings()), openingOf(twdCash.ID, "2026-10-01", amount, 0))
	return l
}

// cashLedger 是現金帳戶在 2026-10-01 開帳、期初餘額 1000 的記憶體帳本。
func cashLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return openedCash(t, 1000)
}

func newCount(date string, actual int64) rules.NewTransaction {
	return rules.NewTransaction{TxID: countID, Entry: rules.CashCount{Date: date, PaymentAccountID: twdCash.ID, ActualAmount: actual}}
}

// counted 是 cashLedger 上已經送出盤點 newCount(date, actual) 的記憶體帳本：盤點是版本 1。
func counted(t *testing.T, date string, actual int64) rules.Ledger {
	t.Helper()
	_, l := send(t, cashLedger(t), newCount(date, actual))
	return l
}

func recount(date string, actual int64) rules.EditTransaction {
	return rules.EditTransaction{TxID: countID, Entry: rules.CashCount{Date: date, PaymentAccountID: twdCash.ID, ActualAmount: actual}, SeenVersion: 1}
}

// bookBalance 是記憶體帳本 l 中現金帳戶在 date 當天結束時的帳上餘額。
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

// 錢包比帳上多 50 元：差額是 −50，月支出減少 50。
func TestCashCountSurplusIsNegativeUnrecordedCashExpense(t *testing.T) {
	_, l := send(t, cashLedger(t), newCount("2026-10-20", 1050))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -50},
		{account: twdCash.ID, amount: 50},
	})
}

func TestCashCountWithNoDifferenceRecordsNothing(t *testing.T) {
	commit, _ := send(t, cashLedger(t), newCount("2026-10-20", 1000))
	if len(commit.Targets) != 0 || len(commit.Rows.Transactions) != 0 || len(commit.Rows.Postings) != 0 {
		t.Errorf("差額為 0 時不送任何交易，收到 %+v", commit)
	}
}

// 期初 2000、記過 120 的現金支出，帳上餘額 1880；錢包 1500，差額 380。盤點後餘額等於實際金額 1500。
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

// 帳上餘額只算到盤點日當天：10/25 的支出不算進 10/20 的盤點。
func TestCashCountBookBalanceStopsAtTheCountDate(t *testing.T) {
	_, l := send(t, cashLedger(t), rules.NewTransaction{TxID: "later", Entry: expense("2026-10-25", "lunch", twdCash.ID, 300)})
	if got := bookBalance(t, l, "2026-10-20"); got != 1000 {
		t.Errorf("帳上餘額是 %d，要 1000", got)
	}
}

// 同一次送出先記一筆現金支出再盤點：帳上餘額算進前面那筆。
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

// 帳上餘額要從現金帳戶的全部交易算：記憶體帳本沒有它時是缺少，不猜一個餘額。
func TestCashCountWithoutTheAccountsTransactionsIsMissing(t *testing.T) {
	s := countSettings()
	l, err := rules.NewLedger(0, s).WithCurrency(0, "JPY", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertMissing(t, assemble(l, newCount("2026-10-20", 900)), rules.MissingItem{Kind: rules.MissingAccount, ID: twdCash.ID})
}

// 改實際金額：差額依盤點日的帳上餘額（不含這筆）重算，餘額等於新的實際金額。稽核紀錄記實際金額和差額。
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

// 改盤點日：差額依新日期的帳上餘額重算，月彙總跟著搬。12/2 記了 300，12/3 的帳上餘額是 700，錢包 900 比帳上多 200。
func TestRecountOnAnotherDateMovesTheDifferenceToThatMonth(t *testing.T) {
	_, l := send(t, counted(t, "2026-11-07", 900), rules.NewTransaction{TxID: "dec", Entry: expense("2026-12-02", "lunch", twdCash.ID, 300)})
	_, l = send(t, l, recount("2026-12-03", 900))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -200},
		{account: twdCash.ID, amount: 200},
	})
}

// 重算出的差額是 0 時刪除這筆盤點：月彙總回到沒有盤點的狀態。
func TestRecountWithNoDifferenceDeletesTheCount(t *testing.T) {
	commit, l := send(t, counted(t, "2026-11-09", 900), recount("2026-11-09", 1000))
	if row, _ := l.Transaction(countID); row.DeletedAt == nil {
		t.Errorf("盤點要刪除，交易列是 %+v", row.TransactionRow)
	}
	if len(commit.Rows.Postings) != 0 {
		t.Errorf("刪除不送分錄，收到 %+v", commit.Rows.Postings)
	}
	if got := bookBalance(t, l, "2026-11-09"); got != 1000 {
		t.Errorf("刪除盤點後的帳上餘額是 %d，要 1000", got)
	}
}

func TestRecountBeforeTheOpeningDateIsRejected(t *testing.T) {
	err := assemble(counted(t, "2026-11-08", 900), recount("2026-09-30", 900))
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

// 盤點的是那個帳戶的錢包：修改不能把盤點換到別的現金帳戶。
func TestRecountCannotMoveToAnotherCashAccount(t *testing.T) {
	err := assemble(counted(t, "2026-11-08", 900),
		rules.EditTransaction{TxID: countID, Entry: rules.CashCount{Date: "2026-11-08", PaymentAccountID: jpyCash.ID, ActualAmount: 900}, SeenVersion: 1})
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "現金盤點不能換到別的現金帳戶")
}

// 現金盤點要改錢包的實際金額，差額由系統重算：不能改成支出；支出也不能改成現金盤點。
func TestCashCountCannotBeEditedAsAnotherKind(t *testing.T) {
	err := assemble(counted(t, "2026-11-13", 900),
		rules.EditTransaction{TxID: countID, Entry: expense("2026-11-13", "lunch", twdCash.ID, 50), SeenVersion: 1})
	assertInputError(t, err, rules.CodeKindChanged, "")
	_, l := send(t, cashLedger(t), rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-11-14", "lunch", twdCash.ID, 50)})
	err = assemble(l, rules.EditTransaction{TxID: "lunch-1", Entry: rules.CashCount{Date: "2026-11-14", PaymentAccountID: twdCash.ID, ActualAmount: 900}, SeenVersion: 1})
	assertInputError(t, err, rules.CodeKindChanged, "")
}
