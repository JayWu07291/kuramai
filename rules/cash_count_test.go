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

// 差額是 0 的盤點保留：有交易列和輸入，沒有分錄。之後補記較早的交易時，差額有輸入可以重算。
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

// 補記盤點日之前的現金支出：盤點成為連帶交易，差額依新的帳上餘額重算，盤點後的帳上餘額仍等於實際金額。
// 期初 1000、盤點 900（差額 100）；補記 10/05 的 120，帳上餘額 880，錢包比帳上多 20。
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

// 連帶重算的盤點，稽核紀錄記差額和盤點前的帳上餘額的變化，原因是「盤點差額重算」。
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

// 修改盤點日之前的交易：盤點跟著重算。期初 1000、10/05 支出 120、盤點 900（差額 −20）；支出改成 300，帳上 700，錢包多 200，差額 −200。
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

// 刪除盤點日之前的交易：盤點跟著重算。期初 1000、10/05 支出 120、盤點 800（差額 80）；刪除支出後帳上 1000，差額 200。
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

// 連帶重算後差額變成 0 的盤點保留，沒有分錄；之後再補記較早的交易，差額從 0 變成不是 0。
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

// 現金盤點排在當天的最後：同一天的付款和盤點，先記付款或先記盤點，結果相同。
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

// 外幣現金帳戶的盤點依換匯成本換算台幣：補記一筆換進同幣別銀行帳戶的較早兌換，換匯成本改變，盤點成為連帶交易。
// 3/01 用 14,500 換 50,000 日圓進現金（0.29），3/05 盤點錢包 49,000，差額 1,000 日圓是 290；
// 補記 2/28 用 20,000 換 50,000 日圓進銀行（0.4），換匯成本變成 34,500 ÷ 100,000，差額 1,000 日圓是 345。
func TestEarlierExchangeRevaluesAForeignCashCount(t *testing.T) {
	_, l := fxSend(t, propertyLedger(t), nil, rules.NewTransaction{TxID: "ex-cash", Entry: exchangeIn("2027-03-01", 14500, 50000*yen)})
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: countID, Entry: rules.CashCount{Date: "2027-03-05", PaymentAccountID: jpyCash.ID, ActualAmount: 49000 * yen}})
	if got := homeOf(t, l, countID); got != 290 {
		t.Fatalf("盤點的台幣金額是 %d，要 290", got)
	}
	commit, l := fxSend(t, l, nil, rules.NewTransaction{TxID: "ex-bank", Entry: rules.Transfer{
		Date: "2027-02-28", FromAccountID: post.ID, ToAccountID: jpyBank.ID, Amount: 20000, ToAmount: 50000 * yen,
	}})
	assertCascaded(t, commit, countID)
	if got := homeOf(t, l, countID); got != 345 {
		t.Errorf("盤點的台幣金額是 %d，要依新的換匯成本算成 345", got)
	}
}

// assertCascaded 檢查交易 txID 在送出中是連帶交易：有交易列，不在 targets。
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

// 修改後差額是 0 的盤點保留：交易列留著，分錄整組換成沒有，月彙總回到沒有差額的狀態。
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
