package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// cell 是月彙總的一格：月份 × 付款帳戶或子類別。
type cell struct{ month, account, subcategory string }

// summaryOf 把送出的月彙總整理成 格 → 新值。同一格出現 2 次時測試失敗。
func summaryOf(t *testing.T, commit rules.Commit) map[cell]int64 {
	t.Helper()
	out := map[cell]int64{}
	for _, r := range commit.Rows.MonthlySummary {
		c := cell{month: r.Month}
		if r.PaymentAccountID != nil {
			c.account = *r.PaymentAccountID
		}
		if r.SubcategoryID != nil {
			c.subcategory = *r.SubcategoryID
		}
		if _, dup := out[c]; dup {
			t.Fatalf("月彙總的 %+v 有兩列", c)
		}
		out[c] = r.Amount
	}
	return out
}

func assertSummary(t *testing.T, got, want map[cell]int64) {
	t.Helper()
	for c, w := range want {
		if g, ok := got[c]; !ok {
			t.Errorf("缺少 %+v 的新值，要 %d", c, w)
		} else if g != w {
			t.Errorf("%+v 的新值是 %d，要 %d", c, g, w)
		}
	}
	for c, g := range got {
		if _, ok := want[c]; !ok {
			t.Errorf("多了 %+v 的新值 %d：這格沒有受影響", c, g)
		}
	}
}

// storedExpense 是讀到的一筆台幣支出：子類別 +amount、付款帳戶 −amount。
func storedExpense(id, date, subcategory, account string, amount int64) rules.StoredTransaction {
	method := rules.MethodCash
	return rules.StoredTransaction{
		ID: id, Kind: "expense", Date: date, Item: "支出", PaymentMethod: &method, Version: 1,
		CreatedAt: "2026-10-01T00:00:00Z", UpdatedAt: "2026-10-01T00:00:00Z",
		Postings: []rules.StoredPosting{
			{SubcategoryID: &subcategory, Amount: amount},
			{PaymentAccountID: &account, Amount: -amount},
		},
	}
}

func expense(date, subcategory, account string, amount int64) rules.Expense {
	return rules.Expense{
		Date: date, Item: "支出", SubcategoryID: subcategory, PaymentAccountID: account,
		PaymentMethod: rules.MethodCash, Amount: amount, Currency: rules.HomeCurrency,
	}
}

func summaryInput(history map[string][]rules.StoredTransaction, changes ...rules.Change) rules.CommitInput {
	return rules.CommitInput{
		Changes: changes,
		History: withMonths(history),
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

// 11 月已經有一筆 100 元的現金午餐，再記一筆 180 元的現金午餐：
// 午餐和現金這 2 格的新值是該格全部分錄的總和，別的格（早餐）沒有受影響，不送。
func TestMonthlySummaryCellIsTheSumOfItsPostings(t *testing.T) {
	history := map[string][]rules.StoredTransaction{
		"2026-11": {
			storedExpense("a", "2026-11-03", "lunch", "cash", 100),
			storedExpense("b", "2026-11-04", "breakfast", "esun", 60),
		},
	}
	commit, err := rules.AssembleCommit(summaryInput(history,
		rules.NewTransaction{TxID: "new", Entry: expense("2026-11-11", "lunch", "cash", 180)},
	))
	if err != nil {
		t.Fatal(err)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: "lunch"}: 280,
		{month: "2026-11", account: "cash"}:      -280,
	})
}

// 把 11 月 3 日 100 元的現金午餐改到 10 月 31 日、刷卡 120 元的晚餐：
// 11 月的午餐和現金扣掉它，10 月的晚餐和玉山加上它。2 個月份都用該格全部分錄的總和。
func TestEditingToAnotherMonthUpdatesCellsOfBothMonths(t *testing.T) {
	moved := storedExpense("a", "2026-11-03", "lunch", "cash", 100)
	history := map[string][]rules.StoredTransaction{
		"2026-11": {moved, storedExpense("b", "2026-11-05", "lunch", "cash", 70)},
		"2026-10": {storedExpense("c", "2026-10-20", "dinner", "esun", 300)},
	}
	commit, err := rules.AssembleCommit(summaryInput(history,
		rules.EditTransaction{Before: moved, Entry: expense("2026-10-31", "dinner", "esun", 120)},
	))
	if err != nil {
		t.Fatal(err)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: "lunch"}:  70,
		{month: "2026-11", account: "cash"}:       -70,
		{month: "2026-10", subcategory: "dinner"}: 420,
		{month: "2026-10", account: "esun"}:       -420,
	})
}

// 刪掉 11 月唯一的一筆午餐：午餐和現金的新值是 0，要送出，Worker 才會把舊值覆寫掉。
func TestDeletingTheOnlyTransactionOfACellOverwritesItWithZero(t *testing.T) {
	only := storedExpense("a", "2026-11-03", "lunch", "cash", 100)
	history := map[string][]rules.StoredTransaction{"2026-11": {only}}
	commit, err := rules.AssembleCommit(summaryInput(history, rules.DeleteTransaction{Before: only}))
	if err != nil {
		t.Fatal(err)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: "lunch"}: 0,
		{month: "2026-11", account: "cash"}:      0,
	})
}

// 只讀到 11 月，交易卻改到 10 月：10 月其他交易的分錄不知道，算不出新值。
func TestMissingMonthInHistoryIsAnError(t *testing.T) {
	moved := storedExpense("a", "2026-11-03", "lunch", "cash", 100)
	history := map[string][]rules.StoredTransaction{"2026-11": {moved}}
	_, err := rules.AssembleCommit(summaryInput(history,
		rules.EditTransaction{Before: moved, Entry: expense("2026-10-31", "lunch", "cash", 100)},
	))
	if err == nil {
		t.Error("history 缺少受影響的 10 月時要回傳錯誤")
	}
}

// 移植自舊的 ledger-invariants.test.ts（只有支出；收入、盤點、期初餘額由 #159 之後的 ticket 加入）：
// 同一次送出混著新增、修改、刪除，每一格的新值仍是該格沒有刪除的交易的分錄總和。
// 已經刪除、仍在讀到的列表中的交易不計入。
func TestMixedChangesInOneCommitKeepEachCellEqualToItsPostings(t *testing.T) {
	edited := storedExpense("a", "2026-11-03", "lunch", "cash", 100)
	deleted := storedExpense("b", "2026-11-04", "lunch", "esun", 50)
	gone := storedExpense("c", "2026-11-05", "lunch", "cash", 999)
	deletedAt := "2026-11-06T00:00:00Z"
	gone.DeletedAt = &deletedAt
	history := map[string][]rules.StoredTransaction{
		"2026-11": {edited, deleted, gone, storedExpense("d", "2026-11-07", "dinner", "cash", 200)},
	}
	commit, err := rules.AssembleCommit(summaryInput(history,
		rules.NewTransaction{TxID: "new", Entry: expense("2026-11-11", "lunch", "esun", 30)},
		rules.EditTransaction{Before: edited, Entry: expense("2026-11-03", "lunch", "cash", 130)},
		rules.DeleteTransaction{Before: deleted},
	))
	if err != nil {
		t.Fatal(err)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", subcategory: "lunch"}: 160,
		{month: "2026-11", account: "cash"}:      -330,
		{month: "2026-11", account: "esun"}:      -30,
	})
}

// 同一筆交易在一次送出中只能是 1 個修改的目標：先改再刪的分錄會被重複計入月彙總，Worker 也會擋下重複的目標交易。
func TestSameTransactionInTwoChangesIsAnError(t *testing.T) {
	lunch := storedExpense("a", "2026-11-03", "lunch", "cash", 100)
	history := map[string][]rules.StoredTransaction{"2026-11": {lunch}}
	_, err := rules.AssembleCommit(summaryInput(history,
		rules.EditTransaction{Before: lunch, Entry: expense("2026-11-03", "lunch", "cash", 130)},
		rules.DeleteTransaction{Before: lunch},
	))
	if err == nil {
		t.Error("同一筆交易出現在 2 個修改時要回傳錯誤")
	}
}
