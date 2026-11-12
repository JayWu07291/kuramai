package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 現金盤點（GLOSSARY「現金盤點」），移植自舊的 worker/test/cash-count.test.ts。
// 舊測試的帳戶都先記一筆期初餘額 1000，帳上餘額才有東西可比；這裡也一樣。

const countID = "count-1"

// cashLedger 是現金帳戶在 2026-10-01 開帳、期初餘額 1000 的帳本。10 月和 11 月的交易都讀到了。
func cashLedger() rules.History {
	h := ledgerHistory()
	h.Subcategories = append(h.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	opening := storedOpening(twdCash.ID, "2026-10-01", 1000)
	h.MonthTransactions = map[string][]rules.StoredTransaction{"2026-10": {opening}, "2026-11": {}}
	h.AccountTransactions = map[string][]rules.StoredTransaction{twdCash.ID: {opening}}
	return h
}

// storedOpening 是讀到的台幣帳戶期初餘額：只有付款帳戶 1 筆分錄。
func storedOpening(account, date string, amount int64) rules.StoredTransaction {
	return rules.StoredTransaction{
		ID: rules.OpeningTxID(account), Kind: string(rules.KindOpeningBalance), Date: date, Item: "期初餘額", Version: 1,
		CreatedAt: date + "T00:00:00Z", UpdatedAt: date + "T00:00:00Z",
		Postings: []rules.StoredPosting{{PaymentAccountID: &account, Amount: amount}},
	}
}

func countInput(h rules.History, changes ...rules.Change) rules.CommitInput {
	return rules.CommitInput{Changes: changes, History: h, Now: time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC), Actor: "iphone"}
}

func newCount(date string, actual int64) rules.NewTransaction {
	return rules.NewTransaction{TxID: countID, Entry: rules.CashCount{Date: date, PaymentAccountID: twdCash.ID, ActualAmount: actual}}
}

// withStored 把讀到的交易放進它的月份，和每個它有分錄的付款帳戶的交易。
func withStored(h rules.History, txs ...rules.StoredTransaction) rules.History {
	for _, tx := range txs {
		month := tx.Date[:7]
		h.MonthTransactions[month] = append(h.MonthTransactions[month], tx)
		seen := map[string]bool{}
		for _, p := range tx.Postings {
			if p.PaymentAccountID != nil && !seen[*p.PaymentAccountID] {
				seen[*p.PaymentAccountID] = true
				h.AccountTransactions[*p.PaymentAccountID] = append(h.AccountTransactions[*p.PaymentAccountID], tx)
			}
		}
	}
	return h
}

// storedCount 是讀到的一筆台幣現金盤點：未記錄的現金支出 +difference、現金帳戶 −difference。
func storedCount(date string, actual, difference int64) rules.StoredTransaction {
	sub, account := rules.UnrecordedCashID, twdCash.ID
	return rules.StoredTransaction{
		ID: countID, Kind: string(rules.KindCashCount), Date: date, Item: "現金盤點", Version: 1, ActualAmount: &actual,
		CreatedAt: date + "T09:00:00Z", UpdatedAt: date + "T09:00:00Z",
		Postings: []rules.StoredPosting{
			{SubcategoryID: &sub, Amount: difference},
			{PaymentAccountID: &account, Amount: -difference},
		},
	}
}

func recount(before rules.StoredTransaction, date string, actual int64) rules.EditTransaction {
	return rules.EditTransaction{Before: before, Entry: rules.CashCount{Date: date, PaymentAccountID: twdCash.ID, ActualAmount: actual}}
}

func TestCashCountShortfallIsUnrecordedCashExpense(t *testing.T) {
	commit := assemble(t, countInput(cashLedger(), newCount("2026-10-20", 900)))
	assertPostings(t, commit, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 100},
		{account: twdCash.ID, amount: -100},
	})
}

// 錢包比帳上多 50 元：差額是 −50，月支出減少 50。
func TestCashCountSurplusIsNegativeUnrecordedCashExpense(t *testing.T) {
	commit := assemble(t, countInput(cashLedger(), newCount("2026-10-20", 1050)))
	assertPostings(t, commit, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -50},
		{account: twdCash.ID, amount: 50},
	})
}

func TestCashCountWithNoDifferenceRecordsNothing(t *testing.T) {
	commit := assemble(t, countInput(cashLedger(), newCount("2026-10-20", 1000)))
	if len(commit.Targets) != 0 || len(commit.Rows.Transactions) != 0 || len(commit.Rows.Postings) != 0 || len(commit.Rows.MonthlySummary) != 0 {
		t.Errorf("差額為 0 時不送任何交易，收到 %+v", commit)
	}
}

// 期初 2000、記過 120 的現金支出，帳上餘額 1880；錢包 1500，差額 380。盤點後餘額等於實際金額 1500。
func TestCashCountBookBalanceIncludesRecordedExpenses(t *testing.T) {
	h := withStored(cashLedger(), storedExpense("lunch-1", "2026-10-05", "lunch", twdCash.ID, 120))
	h.MonthTransactions["2026-10"][0] = storedOpening(twdCash.ID, "2026-10-01", 2000)
	h.AccountTransactions[twdCash.ID][0] = storedOpening(twdCash.ID, "2026-10-01", 2000)
	commit := assemble(t, countInput(h, newCount("2026-10-20", 1500)))
	assertPostings(t, commit, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 380},
		{account: twdCash.ID, amount: -380},
	})
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-10", subcategory: rules.UnrecordedCashID}: 380,
		{month: "2026-10", account: twdCash.ID}:                 1500,
	})
}

// 帳上餘額只算到盤點日當天：10/25 的支出不算進 10/20 的盤點。
func TestCashCountBookBalanceStopsAtTheCountDate(t *testing.T) {
	h := withStored(cashLedger(), storedExpense("later", "2026-10-25", "lunch", twdCash.ID, 300))
	balance, err := rules.BookBalance(h, twdCash.ID, "2026-10-20", "")
	if err != nil {
		t.Fatal(err)
	}
	if balance != 1000 {
		t.Errorf("帳上餘額是 %d，要 1000", balance)
	}
}

// 同一次送出先記一筆現金支出再盤點：帳上餘額算進前面那筆。
func TestCashCountBookBalanceIncludesEarlierChangesInTheSameCommit(t *testing.T) {
	commit := assemble(t, countInput(cashLedger(),
		rules.NewTransaction{TxID: "lunch-1", Entry: expense("2026-10-05", "lunch", twdCash.ID, 120)},
		newCount("2026-10-20", 800),
	))
	assertPostings(t, commit, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 80},
		{account: twdCash.ID, amount: -80},
	})
}

// 差額記在盤點日的月份：11 月的盤點只動 11 月的格。
func TestCashCountDifferenceIsInTheMonthOfTheCountDate(t *testing.T) {
	commit := assemble(t, countInput(cashLedger(), newCount("2026-11-02", 800)))
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: rules.UnrecordedCashID}: 200,
		{month: "2026-11", account: twdCash.ID}:                 -200,
	})
}

func TestCashCountWithAnEmptyWalletIsAllowed(t *testing.T) {
	commit := assemble(t, countInput(cashLedger(), newCount("2026-10-20", 0)))
	assertPostings(t, commit, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 1000},
		{account: twdCash.ID, amount: -1000},
	})
}

func TestCashCountKeepsTheActualAmountOnTheTransaction(t *testing.T) {
	commit := assemble(t, countInput(cashLedger(), newCount("2026-10-21", 990)))
	row := commit.Rows.Transactions[0]
	if row.Kind != "cash_count" || row.Item != "現金盤點" || row.ActualAmount == nil || *row.ActualAmount != 990 || row.PaymentMethod != nil {
		t.Errorf("交易列是 %+v，要種類 cash_count、品項現金盤點、實際金額 990、沒有付款方式", row)
	}
}

func TestCashCountInputRules(t *testing.T) {
	archived := cashLedger()
	archived.PaymentAccounts[0].Archived = true
	cases := []struct {
		name    string
		history rules.History
		count   rules.CashCount
		code    rules.ErrorCode
	}{
		{"銀行帳戶不能做現金盤點", cashLedger(), rules.CashCount{Date: "2026-10-20", PaymentAccountID: twdBank.ID, ActualAmount: 100}, rules.CodeNotCashAccount},
		{"封存的現金帳戶不能做現金盤點", archived, rules.CashCount{Date: "2026-10-20", PaymentAccountID: twdCash.ID, ActualAmount: 900}, rules.CodeArchivedAccount},
		{"找不到帳戶", cashLedger(), rules.CashCount{Date: "2026-10-20", PaymentAccountID: "no-such", ActualAmount: 100}, rules.CodeInvalidPaymentAccount},
		{"盤點日早於開帳日", cashLedger(), rules.CashCount{Date: "2026-09-30", PaymentAccountID: twdCash.ID, ActualAmount: 1000}, rules.CodeBeforeOpeningDate},
		{"實際金額是負的", cashLedger(), rules.CashCount{Date: "2026-10-20", PaymentAccountID: twdCash.ID, ActualAmount: -1}, rules.CodeInvalidAmount},
		{"盤點日不存在", cashLedger(), rules.CashCount{Date: "2026-02-30", PaymentAccountID: twdCash.ID, ActualAmount: 100}, rules.CodeInvalidDate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := rules.AssembleCommit(countInput(c.history, rules.NewTransaction{TxID: countID, Entry: c.count}))
			assertInputError(t, err, c.code, "")
		})
	}
}

func TestCashCountWithoutTheAccountsTransactionsIsAnError(t *testing.T) {
	h := cashLedger()
	h.AccountTransactions = nil
	if _, err := rules.AssembleCommit(countInput(h, newCount("2026-10-20", 900))); err == nil {
		t.Error("history 缺少現金帳戶的交易時要回傳錯誤：算不出帳上餘額")
	}
}

// 改實際金額：差額依盤點日的帳上餘額（不含這筆）重算，餘額等於新的實際金額。稽核紀錄記實際金額和差額。
func TestRecountRecomputesTheDifferenceWithoutItself(t *testing.T) {
	before := storedCount("2026-11-05", 900, 100)
	commit := assemble(t, countInput(withStored(cashLedger(), before), recount(before, "2026-11-05", 950)))
	assertPostings(t, commit, countID, []posting{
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
}

// 改盤點日：差額依新日期的帳上餘額重算，月彙總跟著搬。12/2 記了 300，12/3 的帳上餘額是 700，錢包 900 比帳上多 200。
func TestRecountOnAnotherDateMovesTheDifferenceToThatMonth(t *testing.T) {
	before := storedCount("2026-11-07", 900, 100)
	h := withStored(cashLedger(), before, storedExpense("dec", "2026-12-02", "lunch", twdCash.ID, 300))
	commit := assemble(t, countInput(h, recount(before, "2026-12-03", 900)))
	assertPostings(t, commit, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: -200},
		{account: twdCash.ID, amount: 200},
	})
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: rules.UnrecordedCashID}: 0,
		{month: "2026-11", account: twdCash.ID}:                 0,
		{month: "2026-12", subcategory: rules.UnrecordedCashID}: -200,
		{month: "2026-12", account: twdCash.ID}:                 -100,
	})
}

// 重算出的差額是 0 時刪除這筆盤點：月彙總回到沒有盤點的狀態。
func TestRecountWithNoDifferenceDeletesTheCount(t *testing.T) {
	before := storedCount("2026-11-09", 900, 100)
	commit := assemble(t, countInput(withStored(cashLedger(), before), recount(before, "2026-11-09", 1000)))
	if row := commit.Rows.Transactions[0]; row.DeletedAt == nil {
		t.Errorf("盤點要刪除，交易列是 %+v", row)
	}
	if len(commit.Rows.Postings) != 0 {
		t.Errorf("刪除不送分錄，收到 %+v", commit.Rows.Postings)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: rules.UnrecordedCashID}: 0,
		{month: "2026-11", account: twdCash.ID}:                 0,
	})
}

func TestRecountBeforeTheOpeningDateIsRejected(t *testing.T) {
	before := storedCount("2026-11-08", 900, 100)
	_, err := rules.AssembleCommit(countInput(withStored(cashLedger(), before), recount(before, "2026-09-30", 900)))
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

// 盤點的是那個帳戶的錢包：修改不能把盤點換到別的現金帳戶。
func TestRecountCannotMoveToAnotherCashAccount(t *testing.T) {
	before := storedCount("2026-11-08", 900, 100)
	in := countInput(withStored(cashLedger(), before), rules.EditTransaction{Before: before, Entry: rules.CashCount{Date: "2026-11-08", PaymentAccountID: jpyCash.ID, ActualAmount: 900}})
	_, err := rules.AssembleCommit(in)
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "現金盤點不能換到別的現金帳戶")
}

func TestDeletedCashCountLeavesTheCellsAsWithoutIt(t *testing.T) {
	before := storedCount("2026-11-10", 900, 100)
	commit := assemble(t, countInput(withStored(cashLedger(), before), rules.DeleteTransaction{Before: before}))
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: rules.UnrecordedCashID}: 0,
		{month: "2026-11", account: twdCash.ID}:                 0,
	})
}

// 移植自舊的 ledger-invariants.test.ts：同一次送出混著期初餘額、新增、刪除和現金盤點，每一格的新值仍是該格沒有刪除的交易的分錄總和。
// 現金：期初 1000、刪掉 100 的午餐、新增 120 的晚餐，帳上 880，錢包 850，差額 30。
func TestMixedChangesWithOpeningAndCountKeepEachCellEqualToItsPostings(t *testing.T) {
	gone := storedExpense("gone", "2026-10-03", "lunch", twdCash.ID, 100)
	h := withStored(cashLedger(), gone)
	commit := assemble(t, countInput(h,
		openingOf(twdBank.ID, "2026-10-01", 7000, 0),
		rules.DeleteTransaction{Before: gone},
		rules.NewTransaction{TxID: "dinner", Entry: expense("2026-10-04", "dinner", twdCash.ID, 120)},
		newCount("2026-10-20", 850),
	))
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-10", account: twdBank.ID}:                 7000,
		{month: "2026-10", account: twdCash.ID}:                 850,
		{month: "2026-10", subcategory: "lunch"}:                0,
		{month: "2026-10", subcategory: "dinner"}:               120,
		{month: "2026-10", subcategory: rules.UnrecordedCashID}: 30,
	})
}

// 現金盤點要改錢包的實際金額，差額由系統重算：不能改成支出；支出也不能改成現金盤點。
func TestCashCountCannotBeEditedAsAnotherKind(t *testing.T) {
	before := storedCount("2026-11-13", 900, 100)
	h := withStored(cashLedger(), before)
	_, err := rules.AssembleCommit(countInput(h, rules.EditTransaction{Before: before, Entry: expense("2026-11-13", "lunch", twdCash.ID, 50)}))
	assertInputError(t, err, rules.CodeKindChanged, "")
	lunch := storedExpense("lunch-1", "2026-11-14", "lunch", twdCash.ID, 50)
	_, err = rules.AssembleCommit(countInput(withStored(cashLedger(), lunch), recount(lunch, "2026-11-14", 900)))
	assertInputError(t, err, rules.CodeKindChanged, "")
}
