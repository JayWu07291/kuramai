package main

import (
	"fmt"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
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

func injectReadConflicts(t *testing.T, a *app, prefix, date, item string, maxConflicts int) *int {
	t.Helper()
	calls := 0
	a.back.afterRead = func() {
		calls++
		if calls <= maxConflicts {
			commitExpense(t, a, fmt.Sprintf("%s-%d", prefix, calls), date, item, 100_000)
		}
	}
	return &calls
}

func TestHomeReloadReschedulesOnVersionConflictUntilSuccess(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	calls := injectReadConflicts(t, a, "home-ok", "2026-11-05", "衝突後便當", readConsistencyAttempts*2)

	a.state.ShowMonth("2026-11")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	a.reload()
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "衝突後便當")
	if *calls != readConsistencyAttempts*2+1 {
		t.Errorf("讀取檢查執行 %d 次，預期 %d 次", *calls, readConsistencyAttempts*2+1)
	}
}

func TestHomeReloadShowsErrorAfterConflictRetryLimit(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	calls := injectReadConflicts(t, a, "home-fail", "2026-11-05", "重試後便當", 50)

	a.state.ShowMonth("2026-11")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")
	if want := 12; *calls != want {
		t.Errorf("讀取檢查執行 %d 次，預期 %d 次", *calls, want)
	}

	a.back.afterRead = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "重試後便當")
}

func TestMonthSwitchReschedulesOnVersionConflictUntilSuccess(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	calls := injectReadConflicts(t, a, "month-ok", "2026-10-12", "十月衝突便當", readConsistencyAttempts*2)

	a.showMonth("2026-10")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "2026 年 10 月", "十月衝突便當")
	if *calls != readConsistencyAttempts*2+1 {
		t.Errorf("讀取檢查執行 %d 次，預期 %d 次", *calls, readConsistencyAttempts*2+1)
	}
}

func TestMonthSwitchShowsErrorAfterConflictRetryLimit(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	calls := injectReadConflicts(t, a, "month-fail", "2026-10-12", "十月重試便當", 50)

	a.showMonth("2026-10")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")
	if *calls != 12 {
		t.Errorf("讀取檢查執行 %d 次，預期 %d 次", *calls, 12)
	}

	a.back.afterRead = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "2026 年 10 月", "十月重試便當")
}

func TestStaleMonthSwitchConflictDoesNotRetryOrOverwriteNewMonth(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "sep-1", "2026-09-10", "九月便當", 90_000)
	calls := injectReadConflicts(t, a, "month-stale", "2026-10-12", "十月衝突", readConsistencyAttempts)

	a.showMonth("2026-10")
	a.showMonth("2026-09")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到這個月的帳", "十月衝突")
	wantTexts(t, tt, "2026 年 9 月", "九月便當")
	if *calls != readConsistencyAttempts+1 {
		t.Errorf("過期月份讀取檢查執行 %d 次，預期 %d 次", *calls, readConsistencyAttempts+1)
	}
}

func TestStatsReloadReschedulesOnVersionConflictUntilSuccess(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "stats-oct-seed", "2026-10-10", "十月便當", 100_000)

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	calls := injectReadConflicts(t, a, "stats-ok", "2026-10-12", "統計衝突便當", readConsistencyAttempts*2)
	click(t, tt, "上個月")
	tt.Frame()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "2026 年 10 月", "總支出", "$700", "飲食")
	if *calls != readConsistencyAttempts*2+1 {
		t.Errorf("統計讀取檢查執行 %d 次，預期 %d 次", *calls, readConsistencyAttempts*2+1)
	}
}

func TestStatsReloadShowsErrorAfterConflictRetryLimit(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	calls := injectReadConflicts(t, a, "stats-fail", "2026-11-05", "統計重試便當", 50)

	click(t, tt, "統計")
	tt.Frame()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")
	if *calls != 12 {
		t.Errorf("統計讀取檢查執行 %d 次，預期 %d 次", *calls, 12)
	}

	a.back.afterRead = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "總支出", "$1,200", "飲食")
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

	calls := injectReadConflicts(t, a, "stats-stale", "2026-11-05", "支出衝突", readConsistencyAttempts)
	click(t, tt, "收入")
	a.state.ChooseStatsTab(view.TabBalance)
	tt.Frame()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "結餘", "$47,700", "每天的結餘")
	if *calls != readConsistencyAttempts+1 {
		t.Errorf("過期統計讀取檢查執行 %d 次，預期 %d 次", *calls, readConsistencyAttempts+1)
	}
}

func TestHomeReloadExhaustionAlsoFailsActiveStatsTab(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-1", "2026-11-05", "統計便當", 100_000)

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	injectReadConflicts(t, a, "stats-home-fail", "2026-11-05", "衝突便當", 50)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")
}
