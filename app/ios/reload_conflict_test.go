package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

func commitExpense(t *testing.T, a *app, id, date, item string, amount int64) {
	t.Helper()
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Expense{
			Date: date, Item: item, SubcategoryID: "lunch", PaymentAccountID: "cash",
			PaymentMethod: rules.MethodCash, Amount: amount, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
}

func startConflict(t *testing.T, dbPath string) func() {
	t.Helper()
	db, err := sqlite.Open(bg, dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	schemaRows, err := db.Query(bg, "SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'ledger_meta'")
	if err != nil || len(schemaRows.Values) != 1 {
		_ = db.Close()
		t.Fatalf("讀不到 ledger_meta 定義：%v", err)
	}
	createSQL, ok := schemaRows.Values[0][0].(string)
	if !ok {
		_ = db.Close()
		t.Fatalf("ledger_meta 定義不是字串：%T", schemaRows.Values[0][0])
	}
	verRows, err := db.Query(bg, "SELECT ledger_version FROM ledger_meta WHERE id = 1")
	if err != nil || len(verRows.Values) != 1 {
		_ = db.Close()
		t.Fatalf("讀不到 ledger_version：%v", err)
	}
	savedVer := verRows.Values[0][0]
	if _, err := db.Transaction(bg, []sqlite.Statement{
		{SQL: "DROP TABLE ledger_meta"},
		{SQL: "CREATE VIEW ledger_meta AS SELECT 1 AS id, random() AS ledger_version"},
	}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		if _, err := db.Transaction(bg, []sqlite.Statement{
			{SQL: "DROP VIEW ledger_meta"},
			{SQL: createSQL},
			{SQL: "INSERT INTO ledger_meta (id, ledger_version) VALUES (1, ?)", Args: []any{savedVer}},
		}); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(stop)
	return stop
}

func stepDB(r *testRunner) bool {
	idx := slices.IndexFunc(r.jobs, func(j testJob) bool { return !j.net })
	if idx < 0 {
		return false
	}
	job := r.jobs[idx]
	r.jobs = slices.Delete(r.jobs, idx, idx+1)
	job.run()
	return true
}

func TestHomeReloadReschedulesOnVersionConflictUntilSuccess(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "home-ok", "2026-11-05", "衝突後便當", 100_000)
	stop := startConflict(t, a.back.dbPath)

	a.state.ShowMonth("2026-11")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	a.reload()
	if !stepDB(jobs(a)) {
		t.Fatal("沒有排入首頁重讀工作")
	}
	tt.Frame()
	if jobs(a).dbQueued() != 1 {
		t.Fatalf("版本衝突後應自動重排重讀，佇列數 = %d", jobs(a).dbQueued())
	}
	wantTexts(t, tt, "載入中")

	if !stepDB(jobs(a)) {
		t.Fatal("沒有排入重試工作")
	}
	if jobs(a).dbQueued() != 1 {
		t.Fatalf("持續衝突時應繼續有限次重排，佇列數 = %d", jobs(a).dbQueued())
	}

	stop()
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "衝突後便當")
}

func TestHomeReloadShowsErrorAfterConflictRetryLimit(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "home-fail", "2026-11-05", "重試後便當", 100_000)
	stop := startConflict(t, a.back.dbPath)

	a.state.ShowMonth("2026-11")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	a.reload()
	if !stepDB(jobs(a)) || jobs(a).dbQueued() != 1 {
		t.Fatalf("版本衝突後應至少重排一次，佇列數 = %d", jobs(a).dbQueued())
	}
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")

	stop()
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "重試後便當")
}

func TestMonthSwitchReschedulesOnVersionConflictUntilSuccess(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "month-ok", "2026-10-12", "十月衝突便當", 100_000)
	stop := startConflict(t, a.back.dbPath)

	a.showMonth("2026-10")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	if !stepDB(jobs(a)) || jobs(a).dbQueued() != 1 {
		t.Fatalf("月份切換遇衝突應自動重排重讀，佇列數 = %d", jobs(a).dbQueued())
	}
	tt.Frame()
	wantTexts(t, tt, "載入中")

	stop()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "2026 年 10 月", "十月衝突便當")
}

func TestMonthSwitchShowsErrorAfterConflictRetryLimit(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "month-fail", "2026-10-12", "十月重試便當", 100_000)
	stop := startConflict(t, a.back.dbPath)

	a.showMonth("2026-10")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	if !stepDB(jobs(a)) || jobs(a).dbQueued() != 1 {
		t.Fatalf("月份切換遇衝突應至少重排一次，佇列數 = %d", jobs(a).dbQueued())
	}
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")

	stop()
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "2026 年 10 月", "十月重試便當")
}

func TestStaleMonthSwitchConflictDoesNotRetryOrOverwriteNewMonth(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "sep-1", "2026-09-10", "九月便當", 90_000)
	commitExpense(t, a, "oct-1", "2026-10-12", "十月衝突", 100_000)
	stop := startConflict(t, a.back.dbPath)

	a.showMonth("2026-10")
	a.showMonth("2026-09")
	if got := jobs(a).dbQueued(); got != 2 {
		t.Fatalf("應排入 2 個月份讀取工作，實際 %d", got)
	}
	if !stepDB(jobs(a)) {
		t.Fatal("沒有執行過期月份讀取")
	}
	if got := jobs(a).dbQueued(); got != 1 {
		t.Fatalf("過期月份遇衝突不應重排，剩餘佇列數 = %d", got)
	}

	stop()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到這個月的帳", "十月衝突")
	wantTexts(t, tt, "2026 年 9 月", "九月便當")
}

func TestStatsReloadReschedulesOnVersionConflictUntilSuccess(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "stats-oct-seed", "2026-10-10", "十月便當", 100_000)

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	stop := startConflict(t, a.back.dbPath)
	click(t, tt, "年")
	tt.Frame()
	if !stepDB(jobs(a)) || jobs(a).dbQueued() != 1 {
		t.Fatalf("統計讀取遇衝突應自動重排重讀，佇列數 = %d", jobs(a).dbQueued())
	}
	tt.Frame()
	wantTexts(t, tt, "載入中")

	stop()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "2026 年", "支出明細", "$100", "飲食")
}

func TestStatsReloadShowsErrorAfterConflictRetryLimit(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "stats-fail", "2026-11-05", "統計重試便當", 100_000)
	stop := startConflict(t, a.back.dbPath)

	click(t, tt, "統計")
	tt.Frame()
	if !stepDB(jobs(a)) || jobs(a).dbQueued() != 1 {
		t.Fatalf("統計讀取遇衝突應至少重排一次，佇列數 = %d", jobs(a).dbQueued())
	}
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")

	stop()
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "總支出", "$100", "飲食")
}

func TestStaleStatsSwitchConflictDoesNotRetryOrFailNewTab(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "stats-oct-seed", "2026-10-10", "十月便當", 100_000)
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.NewTransaction{TxID: "pay-1", CreatedAt: noon(), Entry: rules.Income{
			Date: "2026-11-05", Item: "薪資", SubcategoryID: "salary", PaymentAccountID: "esun",
			Amount: 48_000_000, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	stop := startConflict(t, a.back.dbPath)
	click(t, tt, "收入")
	a.state.ChooseStatsTab(view.TabBalance)
	before := jobs(a).dbQueued()
	if before != 1 && before != 2 {
		t.Fatalf("統計切換前佇列數 = %d，預期 1 或 2", before)
	}
	if !stepDB(jobs(a)) {
		t.Fatal("沒有執行過期統計讀取")
	}
	if got := jobs(a).dbQueued(); got != before-1 {
		t.Fatalf("過期統計讀取遇衝突不應重排，before=%d after=%d", before, got)
	}

	stop()
	tt.Frame()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "結餘", "$48,000", "每天的結餘")
}

func TestHomeReloadExhaustionAlsoFailsActiveStatsTab(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-1", "2026-11-05", "統計便當", 100_000)

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	stop := startConflict(t, a.back.dbPath)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	stop()

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")
}

func TestHomeReloadNonConflictErrorDoesNotFailActiveStatsTab(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-ok", "2026-11-05", "統計便當", 100_000)

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "總支出", "$100", "飲食")

	stateFile := filepath.Join(a.dataDir, a.about.channel+".sync_state.json")
	_ = os.Remove(stateFile)
	if err := os.Mkdir(stateFile, 0o700); err != nil {
		t.Fatal(err)
	}

	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "讀不到統計")
	wantTexts(t, tt, "總支出", "$100", "飲食")
	click(t, tt, "首頁")
	tt.Frame()
	wantTexts(t, tt, "讀不到這個月的帳")
}

func TestRetryAfterOpenFailureKeepsRetryingSpinnerDuringConflict(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "retry-open", "2026-11-05", "重開便當", 100_000)
	dbPath := a.back.dbPath
	if err := a.back.store.Close(); err != nil {
		t.Fatal(err)
	}
	a.back = nil
	a.setBackend(nil)
	a.openFailed = true

	stop := startConflict(t, dbPath)
	a.retry()
	if !a.retrying.Peek() {
		t.Fatal("開始重試時 retrying 應為 true")
	}
	if !stepDB(jobs(a)) {
		t.Fatal("沒有排入重開帳本工作")
	}
	if !a.retrying.Peek() {
		t.Fatal("帳本重開成功但讀取仍遇版本衝突時，retrying 應保持為 true")
	}
	if jobs(a).dbQueued() != 1 {
		t.Fatalf("重開後讀取遇衝突應自動重排重讀，佇列數 = %d", jobs(a).dbQueued())
	}

	stop()
	jobs(a).drain()
	tt.Frame()

	if a.retrying.Peek() {
		t.Fatal("重讀完成後 retrying 應為 false")
	}
	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "重開便當")
}
