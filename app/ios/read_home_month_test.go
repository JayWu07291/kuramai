package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
)

func TestMonthSwitchFirstRenderShowsUpdatedMerchantAndBudget(t *testing.T) {
	a, tt, base := startedReadingApp(t,
		rules.NewTransaction{
			TxID:      "tx-oct",
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date:             "2026-10-15",
				SubcategoryID:    "lunch",
				MerchantID:       "bakery",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.MethodCash,
				Item:             "十月拉麵",
				Amount:           180_000,
				Currency:         "TWD",
			},
		},
		rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000}},
	)
	wantTexts(t, tt, "2026 年 11 月")

	bakery := findMerchant(t, base, "bakery")
	bakery.Name = "麵包店二店"
	commitReadingChanges(t, a,
		rules.SaveMerchant{Merchant: bakery},
		rules.SaveBudget{Budget: rules.Budget{Total: 2_000_000}},
	)

	a.showMonth("2026-10")
	tt.Frame()
	wantTexts(t, tt, "2026 年 10 月", "載入中")

	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	tt.Frame()

	noTexts(t, tt, "載入中", "麵包店・十月拉麵")
	wantTexts(t, tt, "2026 年 10 月", "麵包店二店・十月拉麵")

	click(t, tt, "月結餘 $-180，點一下切換到預算")
	tt.Frame()
	wantTexts(t, tt, "剩餘預算", "$1,820")
}

func TestMonthSwitchConflictReschedulesAfterQueuedWriteAndRecovers(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})

	var created int
	var stepCalls int
	var order []string
	a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
		created++
		return scriptedConflict(real, 1, nil, &stepCalls, recordConflictStep(&order))
	}

	a.showMonth("2026-10")
	enqueueDBCommit(t, a, &order, "write", rules.NewTransaction{
		TxID: "queued-oct", CreatedAt: noon(), Entry: rules.Expense{
			Date: "2026-10-18", Item: "排隊寫入拉麵", SubcategoryID: "lunch",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 220_000, Currency: "TWD",
		},
	})

	tt.Frame()
	wantTexts(t, tt, "2026 年 10 月", "載入中")

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行切月首輪讀取")
	}
	tt.Frame()
	wantTexts(t, tt, "2026 年 10 月", "載入中")
	noTexts(t, tt, "讀不到這個月的帳")
	if got := jobs(a).dbQueued(); got != 2 {
		t.Fatalf("衝突重排後佇列應有排隊寫入與重試共 2 筆，實際 %d", got)
	}

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行排隊寫入")
	}
	if !jobs(a).stepDB() {
		t.Fatal("沒有執行重排後的切月第 2 輪")
	}
	tt.Frame()
	tt.Advance(settleTime)
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "2026 年 10 月", "排隊寫入拉麵", "$-220")
	if created != 1 {
		t.Fatalf("應共用同一個 ReadOp：created=%d", created)
	}
	assertQueuedWriteRunsBeforeRetry(t, order, stepCalls)
}

func TestMonthSwitchObeysRetryFlagExhaustionAndManualRetry(t *testing.T) {
	t.Run("retry=false 立即停止不自行重試", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		var steps int
		a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
			return scriptedConflict(real, 0, view.ErrVersionConflict, &steps, nil)
		}

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		if steps != 1 {
			t.Fatalf("Step 回傳 retry=false 時不應重試，實際執行 %d 步", steps)
		}
		noTexts(t, tt, "載入中")
		wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")
	})

	t.Run("切月重試次數完全跟隨 Step 回傳的 retry 旗標不另設上限", func(t *testing.T) {
		for _, wantSteps := range []int{2, 5} {
			a, tt := startedApp(t, func(*app) {})
			commitExpense(t, a, "oct-recover", "2026-10-12", "十月恢復便當", 150_000)

			var steps int
			a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
				return scriptedConflict(real, wantSteps-1, view.ErrVersionConflict, &steps, nil)
			}

			a.showMonth("2026-10")
			for round := 1; round < wantSteps; round++ {
				if !jobs(a).stepDB() {
					t.Fatalf("第 %d 輪沒有排入工作", round)
				}
				tt.Frame()
				wantTexts(t, tt, "載入中")
				noTexts(t, tt, "讀不到這個月的帳")
			}
			if !jobs(a).stepDB() {
				t.Fatalf("第 %d 輪沒有排入工作", wantSteps)
			}
			if jobs(a).dbQueued() != 0 {
				t.Fatalf("第 %d 輪用盡後不應再排入重試，佇列剩 %d", wantSteps, jobs(a).dbQueued())
			}
			tt.Frame()
			tt.Advance(settleTime)

			if steps != wantSteps {
				t.Fatalf("實際執行 %d 輪，要 %d 輪", steps, wantSteps)
			}
			noTexts(t, tt, "載入中")
			wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")

			a.hooks.month = nil
			click(t, tt, "重試")
			jobs(a).drain()
			tt.Frame()
			tt.Advance(settleTime)

			noTexts(t, tt, "載入中", "讀不到這個月的帳")
			wantTexts(t, tt, "2026 年 10 月", "十月恢復便當")
		}
	})
}

func TestMonthSwitchStopsOnCancelAndStaleErrorNeverOverwritesNewMonth(t *testing.T) {
	t.Run("取消時停止重排且不顯示錯誤", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		tr := jobs(a)
		cancelledCtx, cancel := context.WithCancel(bg)
		cancel()
		a.run = &ctxDBRunner{testRunner: tr, ctx: func() context.Context { return cancelledCtx }}

		var steps int
		a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
			return &scriptedStep[view.MonthResult]{
				real: real,
				on: func(ctx context.Context, n int, real readStep[view.MonthResult]) (view.MonthResult, bool, error) {
					steps++
					return real.Step(ctx)
				},
			}
		}

		a.showMonth("2026-10")
		tr.drain()
		tt.Frame()

		if steps != 1 {
			t.Fatalf("取消的請求只應執行 1 步，實際 %d", steps)
		}
		wantTexts(t, tt, "2026 年 10 月", "載入中")
		noTexts(t, tt, "讀不到這個月的帳")
	})

	t.Run("舊月份錯誤不得覆蓋新月份與同月重切", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "sep-ok", "2026-09-10", "九月正常拉麵", 90_000)
		commitExpense(t, a, "oct-ok", "2026-10-10", "十月正常拉麵", 110_000)

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr

		var calls int
		a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
			calls++
			id := calls
			if id == 1 {
				return errorStep[view.MonthResult](errors.New("過期十月讀取錯誤"), nil)
			}
			return real
		}

		a.showMonth("2026-10")
		hr.runWork(0)

		hr.hold = false
		a.showMonth("2026-09")
		a.showMonth("2026-10")
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "十月正常拉麵")
		noTexts(t, tt, "讀不到這個月的帳", "過期十月讀取錯誤")

		hr.release(0)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "十月正常拉麵")
		noTexts(t, tt, "讀不到這個月的帳", "過期十月讀取錯誤")
	})

	t.Run("過期切月衝突不重試也不覆蓋新月份", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "sep-conflict-ok", "2026-09-10", "九月便當", 90_000)
		commitExpense(t, a, "oct-conflict-old", "2026-10-12", "十月衝突", 100_000)

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr

		var octSteps int
		a.hooks.month = func(req view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
			if req.Month == "2026-10" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &octSteps, nil)
			}
			return real
		}

		a.showMonth("2026-10")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆十月讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		a.showMonth("2026-09")
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		hr.release(0)
		if hr.dbQueued() != 0 {
			t.Fatalf("過期十月衝突釋放後不應再排入重試，佇列剩 %d", hr.dbQueued())
		}
		tt.Frame()

		if octSteps != 1 {
			t.Fatalf("過期十月衝突應在 1 輪後停止重試，實際 %d 輪", octSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳", "十月衝突")
		wantTexts(t, tt, "2026 年 9 月", "九月便當")
	})
}

func TestOverviewConflictReschedulesAfterQueuedWriteAndSkipsSyncMeta(t *testing.T) {
	keys := &lockableCreds{CredStore: ksync.NewMemoryCredStore()}
	a, tt := startedApp(t, func(a *app) { a.creds = keys })
	keys.locked = true

	var created int
	var stepCalls int
	var order []string
	a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		created++
		return scriptedConflict(real, 1, nil, &stepCalls, recordConflictStep(&order))
	}

	a.state.ShowMonth("2026-11")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	a.reload()
	enqueueDBCommit(t, a, &order, "write", rules.NewTransaction{
		TxID: "queued-nov", CreatedAt: noon(), Entry: rules.Expense{
			Date: "2026-11-08", Item: "排隊便當", SubcategoryID: "lunch",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 160_000, Currency: "TWD",
		},
	})

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行首頁首輪讀取")
	}
	tt.Frame()
	wantTexts(t, tt, "載入中")
	noTexts(t, tt, "讀不到這個月的帳")
	if got := jobs(a).dbQueued(); got != 2 {
		t.Fatalf("衝突重排後佇列應有排隊寫入與重試共 2 筆，實際 %d", got)
	}

	if a.state.SyncState.Sync.Peek().Unknown || keys.loadedLocked != 0 {
		t.Fatalf("衝突的一輪讀了 %d 次同步資訊", keys.loadedLocked)
	}
	keys.locked = false
	if !jobs(a).stepDB() {
		t.Fatal("沒有執行排隊寫入")
	}
	if !jobs(a).stepDB() {
		t.Fatal("沒有執行重排後的首頁第 2 輪")
	}
	tt.Frame()
	tt.Advance(settleTime)
	tt.Frame()

	noTexts(t, tt, "載入中", "讀不到這個月的帳")
	wantTexts(t, tt, "排隊便當", "$-160")
	if created != 1 {
		t.Fatalf("應共用同一個 ReadOp：created=%d", created)
	}
	assertQueuedWriteRunsBeforeRetry(t, order, stepCalls)
}

func TestOverviewObeysRetryFlagExhaustionAndManualRetry(t *testing.T) {
	t.Run("retry=false 立即停止不自行重試", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		var steps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 0, view.ErrVersionConflict, &steps, nil)
		}

		a.state.ShowMonth("2026-11")
		a.reload()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		if steps != 1 {
			t.Fatalf("Step 回傳 retry=false 時不應重試，實際執行 %d 步", steps)
		}
		noTexts(t, tt, "載入中")
		wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")
	})

	t.Run("完整刷新重試次數完全跟隨 Step 回傳的 retry 旗標並可手動重試恢復", func(t *testing.T) {
		for _, wantSteps := range []int{2, 5} {
			a, tt := startedApp(t, func(*app) {})
			commitExpense(t, a, "nov-recover", "2026-11-05", "重試恢復便當", 130_000)

			var steps int
			a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
				return scriptedConflict(real, wantSteps-1, view.ErrVersionConflict, &steps, nil)
			}

			a.state.ShowMonth("2026-11")
			a.reload()
			for round := 1; round < wantSteps; round++ {
				if !jobs(a).stepDB() {
					t.Fatalf("第 %d 輪沒有排入工作", round)
				}
				tt.Frame()
				wantTexts(t, tt, "載入中")
				noTexts(t, tt, "讀不到這個月的帳")
			}
			if !jobs(a).stepDB() {
				t.Fatalf("第 %d 輪沒有排入工作", wantSteps)
			}
			if jobs(a).dbQueued() != 0 {
				t.Fatalf("第 %d 輪用盡後不應再排入重試，佇列剩 %d", wantSteps, jobs(a).dbQueued())
			}
			tt.Frame()
			tt.Advance(settleTime)

			if steps != wantSteps {
				t.Fatalf("實際執行 %d 輪，要 %d 輪", steps, wantSteps)
			}
			noTexts(t, tt, "載入中")
			wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")
			if access(t, tt, "重試").Disabled {
				t.Fatal("重試用盡後，「重試」按鈕應可按")
			}

			a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
				return scriptedConflict(real, 1, nil, nil, nil)
			}

			click(t, tt, "重試")
			tt.Frame()
			if !access(t, tt, "重試").Disabled {
				t.Fatal("點擊「重試」後，「重試」按鈕應為 Disabled")
			}
			if !jobs(a).stepDB() {
				t.Fatal("沒有執行手動重試第 1 輪")
			}
			tt.Frame()
			if !access(t, tt, "重試").Disabled {
				t.Fatal("手動重試衝突重排期間，「重試」按鈕應保持 Disabled")
			}

			jobs(a).drain()
			tt.Frame()
			tt.Advance(settleTime)

			noTexts(t, tt, "載入中", "讀不到這個月的帳")
			wantTexts(t, tt, "重試恢復便當")
		}
	})
}

func TestOverviewSupersedeAndCancelStopRescheduling(t *testing.T) {
	t.Run("新的完整刷新會取代舊的重試刷新", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-new", "2026-11-06", "最新便當", 140_000)

		var opCalls int
		var oldSteps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			opCalls++
			if opCalls == 1 {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &oldSteps, nil)
			}
			return real
		}

		a.state.ShowMonth("2026-11")
		a.reload()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行舊刷新第 1 輪")
		}
		if oldSteps != 1 {
			t.Fatalf("舊刷新應已執行 1 步，實際 %d", oldSteps)
		}

		a.reload()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		if oldSteps != 1 {
			t.Fatalf("被取代的舊刷新不應再執行，實際執行 %d 步", oldSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "最新便當")
	})

	t.Run("取消時停止重排並釋放重試狀態", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		tr := jobs(a)
		cancelledCtx, cancel := context.WithCancel(bg)
		cancel()
		a.run = &ctxDBRunner{testRunner: tr, ctx: func() context.Context { return cancelledCtx }}

		var steps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					steps++
					return real.Step(ctx)
				},
			}
		}

		a.state.ShowMonth("2026-11")
		a.retry()
		tr.drain()
		tt.Frame()

		if steps != 1 {
			t.Fatalf("取消的請求只應執行 1 步，實際 %d", steps)
		}
		if a.shell.retrying.Peek() {
			t.Fatal("取消後應釋放 retrying 狀態")
		}
		wantTexts(t, tt, "載入中")
		noTexts(t, tt, "讀不到這個月的帳")
	})
}

func TestOverviewConflictRetryStopsWhenMonthSwitches(t *testing.T) {
	t.Run("重試已排入佇列時切月停止重試並釋放狀態", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "oct-switch-1", "2026-10-12", "十月便當", 120_000)

		var steps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 3, view.ErrVersionConflict, &steps, nil)
		}

		a.retry()
		if !a.shell.retrying.Peek() {
			t.Fatal("開始重試後 retrying 應為 true")
		}
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行完整刷新第 1 輪")
		}
		if steps != 1 {
			t.Fatalf("完整刷新應執行 1 步，實際 %d", steps)
		}
		if jobs(a).dbQueued() != 1 {
			t.Fatalf("衝突後應排入 1 筆重試，實際 %d", jobs(a).dbQueued())
		}

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if steps != 1 {
			t.Fatalf("切月後佇列中的完整刷新重試不應再呼叫 Step，實際執行 %d 步", steps)
		}
		if a.shell.retrying.Peek() {
			t.Fatal("切月停止重試後應釋放 retrying 狀態")
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "十月便當")
	})

	t.Run("衝突結果尚未回傳 UI 時切月不再排入重試並釋放狀態", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "oct-switch-2", "2026-10-12", "十月拉麵", 150_000)

		var steps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 3, view.ErrVersionConflict, &steps, nil)
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.retry()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if steps != 1 {
			t.Fatalf("完整刷新應已執行 1 步，實際 %d", steps)
		}

		hr.hold = false
		a.showMonth("2026-10")
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		hr.release(0)
		tt.Frame()

		if hr.dbQueued() != 0 {
			t.Fatalf("切月後釋放衝突結果不應再排入重試，佇列剩 %d", hr.dbQueued())
		}
		if steps != 1 {
			t.Fatalf("切月後不應再執行完整刷新，實際執行 %d 步", steps)
		}
		if a.shell.retrying.Peek() {
			t.Fatal("切月停止重試後應釋放 retrying 狀態")
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "十月拉麵")
	})
}

func TestWriteStepAndStartShareSingleOverviewReadOp(t *testing.T) {
	t.Run("寫入後內嵌讀取遇衝突沿用同一個 ReadOp", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})

		var created int
		var steps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			created++
			return scriptedConflict(real, 1, nil, &steps, nil)
		}

		tap(t, tt, "記一筆", "午餐")
		jobs(a).drain()
		tap(t, tt, "1", "2", "0", "OK")
		tt.Frame()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行寫入工作")
		}
		if created != 1 || steps != 1 {
			t.Fatalf("寫入內嵌首輪應建立 1 個 ReadOp 並執行 1 步：created=%d steps=%d", created, steps)
		}
		if jobs(a).dbQueued() != 1 {
			t.Fatalf("寫入後內嵌讀取衝突應排入 1 筆重試，實際 %d", jobs(a).dbQueued())
		}

		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		if created != 1 || steps != 2 {
			t.Fatalf("寫入後重試應沿用同一個 ReadOp 且只執行 2 步：created=%d steps=%d", created, steps)
		}
		noTexts(t, tt, "讀不到這個月的帳")
		wantTexts(t, tt, "午餐", "$-120")
	})

	t.Run("開啟失敗後重試啟動沿用同一個 ReadOp 並維持不可按狀態", func(t *testing.T) {
		dir := t.TempDir()
		s := entrySettings()
		seed, err := openBackend(bg, backendConfig{
			env: "test", dir: dir, creds: ksync.NewMemoryCredStore(),
			platform: &fakePlatform{}, now: noon, defaults: &s,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := seed.store.Commit(bg, []rules.Change{
			rules.NewTransaction{TxID: "start-recover", CreatedAt: noon(), Entry: rules.Expense{
				Date: "2026-11-05", Item: "重開恢復便當", SubcategoryID: "lunch", PaymentAccountID: "cash",
				PaymentMethod: rules.MethodCash, Amount: 100_000, Currency: "TWD",
			}},
		}, noon(), rules.Rates{}); err != nil {
			_ = seed.store.Close()
			t.Fatal(err)
		}
		dbPath := seed.dbPath
		if err := seed.store.Close(); err != nil {
			t.Fatal(err)
		}
		savedDB := dbPath + ".saved"
		if err := os.Rename(dbPath, savedDB); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dbPath, 0o700); err != nil {
			t.Fatal(err)
		}

		a := newApp(t, dir)
		a.defaults = &s
		tt := tester(a)
		a.start()
		jobs(a).drain()
		t.Cleanup(func() {
			if a.back != nil {
				_ = a.back.store.Close()
			}
		})
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "讀不到這個月的帳", "重試")
		if access(t, tt, "重試").Disabled {
			t.Fatal("開啟失敗顯示錯誤後，「重試」按鈕應可按")
		}

		if err := os.Remove(dbPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(savedDB, dbPath); err != nil {
			t.Fatal(err)
		}

		var created int
		var steps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			created++
			return scriptedConflict(real, 1, nil, &steps, nil)
		}

		click(t, tt, "重試")
		tt.Frame()
		if !access(t, tt, "重試").Disabled {
			t.Fatal("點擊「重試」後，「重試」按鈕應為 Disabled")
		}
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行重開帳本工作")
		}
		tt.Frame()
		if !access(t, tt, "重試").Disabled {
			t.Fatal("重開成功但首輪讀取衝突時，「重試」按鈕應維持 Disabled")
		}
		wantTexts(t, tt, "讀不到這個月的帳", "重試")
		if created != 1 || steps != 1 {
			t.Fatalf("重開首輪應建立 1 個 ReadOp 並執行 1 步：created=%d steps=%d", created, steps)
		}

		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		if created != 1 || steps != 2 {
			t.Fatalf("重開重試應沿用同一個 ReadOp 且只執行 2 步：created=%d steps=%d", created, steps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "重開恢復便當")
	})
}

func TestOverviewConflictExhaustionFailsActiveStatsTab(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-exhaust-1", "2026-11-05", "統計便當", 100_000)

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "總支出", "$100", "飲食")

	var steps int
	a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		return scriptedConflict(real, 3, view.ErrVersionConflict, &steps, nil)
	}

	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	if steps != 4 {
		t.Fatalf("完整刷新應執行 4 輪，實際 %d 輪", steps)
	}
	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")

	a.hooks.overview = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "總支出", "$100", "飲食")
}

func TestOverviewConflictExhaustionFailsActiveSearch(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "srch-ov-exhaust", today, "牛肉麵", 210_000)

	click(t, tt, "搜尋")
	typeSearch(t, tt, "牛肉麵")
	wantTexts(t, tt, "牛肉麵", "$-210", "1 筆")

	var steps int
	a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		return scriptedConflict(real, 3, view.ErrVersionConflict, &steps, nil)
	}

	a.reload()
	jobs(a).drain()
	tt.Frame()

	if steps != 4 {
		t.Fatalf("完整刷新應執行 4 輪，實際 %d 輪", steps)
	}
	wantTexts(t, tt, "搜尋不了", "帳本正在更新，請稍後重試", "重試")

	a.hooks.overview = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "搜尋不了")
	wantTexts(t, tt, "牛肉麵", "$-210", "1 筆")
}

func TestOverviewNonConflictErrorPreservesActiveStatsTab(t *testing.T) {
	t.Run("同步狀態檔錯誤不讓統計頁失敗", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "st-sync-err", "2026-11-05", "統計便當", 100_000)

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
		t.Cleanup(func() { _ = os.RemoveAll(stateFile) })

		a.reload()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		noTexts(t, tt, "讀不到統計")
		wantTexts(t, tt, "總支出", "$100", "飲食")
		click(t, tt, "首頁")
		tt.Frame()
		noTexts(t, tt, "讀不到這個月的帳")
		wantTexts(t, tt, "統計便當", "$-100")
		wantUnknownSync(t, a)
	})

	t.Run("非衝突帳本錯誤不讓統計頁失敗", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "st-disk-err", "2026-11-05", "統計便當", 100_000)

		click(t, tt, "統計")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "總支出", "$100", "飲食")

		a.hooks.overview = func(_ view.OverviewRequest, _ readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](errors.New("總覽磁碟錯誤"), nil)
		}

		a.reload()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		noTexts(t, tt, "讀不到統計")
		wantTexts(t, tt, "總支出", "$100", "飲食")
		click(t, tt, "首頁")
		tt.Frame()
		wantTexts(t, tt, "讀不到這個月的帳", "總覽磁碟錯誤")
	})
}

func TestOverviewNonConflictErrorPreservesActiveSearch(t *testing.T) {
	t.Run("同步狀態檔錯誤不讓搜尋結果失敗", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "srch-sync-err", today, "牛肉麵", 210_000)

		click(t, tt, "搜尋")
		typeSearch(t, tt, "牛肉麵")
		wantTexts(t, tt, "牛肉麵", "$-210", "1 筆")

		stateFile := filepath.Join(a.dataDir, a.about.channel+".sync_state.json")
		_ = os.Remove(stateFile)
		if err := os.Mkdir(stateFile, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(stateFile) })

		a.reload()
		jobs(a).drain()
		tt.Frame()

		noTexts(t, tt, "搜尋不了")
		wantTexts(t, tt, "牛肉麵", "$-210", "1 筆")

		click(t, tt, "返回")
		tt.Advance(settleTime)
		tt.Frame()
		noTexts(t, tt, "讀不到這個月的帳")
		wantTexts(t, tt, "牛肉麵", "$-210")
		wantUnknownSync(t, a)
	})

	t.Run("非衝突帳本錯誤不讓搜尋結果失敗", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "srch-disk-err", today, "牛肉麵", 210_000)

		click(t, tt, "搜尋")
		typeSearch(t, tt, "牛肉麵")
		wantTexts(t, tt, "牛肉麵", "$-210", "1 筆")

		a.hooks.overview = func(_ view.OverviewRequest, _ readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](errors.New("總覽磁碟錯誤"), nil)
		}

		a.reload()
		jobs(a).drain()
		tt.Frame()

		noTexts(t, tt, "搜尋不了")
		wantTexts(t, tt, "牛肉麵", "$-210", "1 筆")

		click(t, tt, "返回")
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "讀不到這個月的帳", "總覽磁碟錯誤")
	})
}

func TestFailedWriteDoesNotSuppressInFlightOverview(t *testing.T) {
	t.Run("直接提交失敗不取消進行中的完整刷新", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "ov-keep-direct", today, "直接失敗後仍顯示便當", 145_000)

		var steps int
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 1, nil, &steps, nil)
		}

		a.state.ShowMonth("2026-11")
		a.reload()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行完整刷新第 1 輪")
		}
		if steps != 1 {
			t.Fatalf("完整刷新應執行 1 步，實際 %d", steps)
		}

		var writeErr error
		a.write(screen.Submission{
			ID:      screen.NewID(),
			Changes: []rules.Change{rules.DeleteTransaction{TxID: "missing-tx"}},
		}, "已刪除", func(err error) { writeErr = err })

		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if writeErr == nil {
			t.Fatal("預期直接提交失敗，實際成功")
		}
		if steps != 2 {
			t.Fatalf("寫入失敗後進行中的完整刷新應繼續完成，實際執行 %d 步", steps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "直接失敗後仍顯示便當", "$-145")
	})

	t.Run("缺匯率抓取失敗不取消進行中的完整刷新", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "rate boom", http.StatusInternalServerError)
		}))
		t.Cleanup(srv.Close)

		a, tt := startedApp(t, func(a *app) {
			a.rates = rates.New(rates.Config{Now: noon, URLs: []string{srv.URL + "/{tag}/{code}"}})
		})
		pastDate := "2026-11-10"
		if _, err := a.back.store.Commit(bg, []rules.Change{
			rules.NewTransaction{
				TxID:      "pending-jpy",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date: pastDate, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy",
					PaymentMethod: rules.MethodCash, Item: "東京拉麵", Amount: 1_000_000, Currency: "JPY",
				},
			},
			rules.NewTransaction{
				TxID:      "ov-keep-rate",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash",
					PaymentMethod: rules.MethodCash, Item: "匯率失敗後仍顯示便當", Amount: 165_000, Currency: "TWD",
				},
			},
		}, noon(), rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: pastDate}}}); err != nil {
			t.Fatal(err)
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.state.ShowMonth("2026-11")
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		var writeErr error
		a.write(screen.Submission{
			ID:      screen.NewID(),
			Changes: []rules.Change{rules.FillEstimate{TxID: "pending-jpy"}},
		}, "已補算", func(err error) { writeErr = err })
		hr.drain()

		if writeErr == nil {
			t.Fatal("預期匯率抓取失敗，實際成功")
		}

		hr.release(0)
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "匯率失敗後仍顯示便當", "$-165")
	})
}

func TestSuccessfulWriteDoesNotSupersedeNewerReload(t *testing.T) {
	t.Run("寫入成功不取消寫入排隊後才發出的新完整刷新", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月")

		var overviewMonths []string
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			overviewMonths = append(overviewMonths, req.Month)
			return real
		}

		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "nov-after-write",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-11-08",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "寫入後新刷便當",
					Amount:           175_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })

		a.state.ShowMonth("2026-11")
		a.reload()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		if len(overviewMonths) != 1 || overviewMonths[0] != "2026-11" {
			t.Fatalf("預期只執行較新的 2026-11 完整刷新，實際執行 %v", overviewMonths)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 11 月", "寫入後新刷便當", "$-175")
	})

	t.Run("連續排隊的兩筆寫入都會反映在畫面上", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})

		var err1, err2 error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "seq-write-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "第一筆便當",
					Amount:           110_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { err1 = err })
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "seq-write-2",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "第二筆咖啡",
					Amount:           90_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { err2 = err })

		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if err1 != nil || err2 != nil {
			t.Fatalf("寫入失敗：err1=%v err2=%v", err1, err2)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "第一筆便當", "第二筆咖啡", "$-200")
	})
}

func TestOlderMonthReadDoesNotOverwriteNewerReload(t *testing.T) {
	t.Run("延遲的舊月份成功讀取不覆蓋較新的同月完整刷新", func(t *testing.T) {
		a, tt, base := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "tx-oct-old",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-15",
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "舊十月便當",
					Amount:           180_000,
					Currency:         "TWD",
				},
			},
			rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000}},
		)

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.showMonth("2026-10")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆舊月份讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		bakery := findMerchant(t, base, "bakery")
		bakery.Name = "麵包店新名"
		commitReadingChanges(t, a,
			rules.SaveMerchant{Merchant: bakery},
			rules.NewTransaction{
				TxID:      "tx-oct-new",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-20",
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "新十月拉麵",
					Amount:           320_000,
					Currency:         "TWD",
				},
			},
			rules.SaveBudget{Budget: rules.Budget{Total: 2_000_000}},
		)

		hr.hold = false
		a.reload()
		hr.drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "麵包店新名・新十月拉麵")

		click(t, tt, "月結餘 $-500，點一下切換到預算")
		tt.Frame()
		wantTexts(t, tt, "剩餘預算", "$1,500")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "2026 年 10 月", "麵包店新名・新十月拉麵", "剩餘預算", "$1,500")
		noTexts(t, tt, "$820", "麵包店・舊十月便當")
	})

	t.Run("延遲的舊月份失敗讀取不覆蓋較新的同月完整刷新", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "tx-oct-ok",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-15",
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月正常便當",
					Amount:           150_000,
					Currency:         "TWD",
				},
			},
		)

		a.hooks.month = func(_ view.MonthRequest, _ readStep[view.MonthResult]) readStep[view.MonthResult] {
			return errorStep[view.MonthResult](errors.New("舊月份磁碟錯誤"), nil)
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.showMonth("2026-10")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆失敗的舊月份讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		a.hooks.month = nil
		a.reload()
		hr.drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "麵包店・十月正常便當")
		noTexts(t, tt, "讀不到這個月的帳", "舊月份磁碟錯誤")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "2026 年 10 月", "麵包店・十月正常便當")
		noTexts(t, tt, "讀不到這個月的帳", "舊月份磁碟錯誤")
	})

	t.Run("較新的完整刷新開始後衝突中的舊月份讀取停止重試", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "tx-oct-retry", "2026-10-15", "十月重試便當", 140_000)

		var monthSteps int
		a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
			return scriptedConflict(real, 1, nil, &monthSteps, nil)
		}

		a.showMonth("2026-10")
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行月份讀取第 1 輪")
		}
		if monthSteps != 1 {
			t.Fatalf("月份讀取應先執行 1 步，實際 %d", monthSteps)
		}

		a.reload()
		jobs(a).drain()
		tt.Advance(settleTime)
		tt.Frame()

		if monthSteps != 1 {
			t.Fatalf("較新的完整刷新開始後舊月份讀取不得重試，實際執行 %d 步", monthSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "十月重試便當", "$-140")
	})

	t.Run("寫入失敗不取消進行中的月份讀取", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "tx-oct-keep", "2026-10-15", "寫入失敗後仍顯示十月", 155_000)

		var monthSteps int
		a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
			return scriptedConflict(real, 1, nil, &monthSteps, nil)
		}

		a.showMonth("2026-10")
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行月份讀取第 1 輪")
		}
		if monthSteps != 1 {
			t.Fatalf("月份讀取應先執行 1 步，實際 %d", monthSteps)
		}

		var writeErr error
		a.write(screen.Submission{
			ID:      screen.NewID(),
			Changes: []rules.Change{rules.DeleteTransaction{TxID: "missing-tx"}},
		}, "已刪除", func(err error) { writeErr = err })

		jobs(a).drain()
		tt.Advance(settleTime)
		tt.Frame()

		if writeErr == nil {
			t.Fatal("預期寫入失敗，實際成功")
		}
		if monthSteps != 2 {
			t.Fatalf("寫入失敗後進行中的月份讀取應繼續完成，實際執行 %d 步", monthSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "寫入失敗後仍顯示十月", "$-155")
	})

	t.Run("寫入成功後的總覽使舊月份讀取失效且不覆蓋寫入後的新月份讀取", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "tx-oct-old-write", "2026-10-12", "舊十月咖啡", 80_000)

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.showMonth("2026-10")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆舊月份讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "tx-oct-written",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-18",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "寫入後新十月便當",
					Amount:           190_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })
		hr.drain()
		tt.Advance(settleTime)
		tt.Frame()

		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		wantTexts(t, tt, "2026 年 10 月", "寫入後新十月便當", "$-190")

		hr.release(0)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "寫入後新十月便當", "$-190")
	})

	t.Run("寫入後才啟動的新月份讀取不被寫入的過期總覽覆蓋", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "tx-oct-base", "2026-10-12", "基礎十月餐", 90_000)
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Advance(settleTime)
		tt.Frame()

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "tx-oct-w1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-15",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "第一筆寫入餐",
					Amount:           120_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆寫入，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		commitExpense(t, a, "tx-oct-later", "2026-10-22", "寫入後才新增的十月餐", 260_000)

		hr.hold = false
		a.showMonth("2026-09")
		a.showMonth("2026-10")
		hr.drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "寫入後才新增的十月餐", "$-260")

		hr.release(0)
		tt.Frame()

		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		wantTexts(t, tt, "2026 年 10 月", "寫入後才新增的十月餐", "$-260")
	})
}

func TestPostWriteOverviewConflictAbortedByMonthSwitchRefreshesAccounts(t *testing.T) {
	t.Run("寫入後總覽重試已排入佇列時切月停止舊月重試並補做新月完整刷新", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-base-1", "2026-11-05", "十一月便當", 100_000)
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		var octSteps, novSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-10" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &octSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					novSteps++
					return real.Step(ctx)
				},
			}
		}

		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "oct-write-switch-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-12",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月寫入餐",
					Amount:           250_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })

		if !jobs(a).stepDB() {
			t.Fatal("沒有執行寫入與首輪總覽")
		}
		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		if octSteps != 1 {
			t.Fatalf("舊月總覽應先執行 1 步，實際 %d", octSteps)
		}
		if jobs(a).dbQueued() != 1 {
			t.Fatalf("衝突後應排入 1 筆重試，實際 %d", jobs(a).dbQueued())
		}

		a.showMonth("2026-11")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if octSteps != 1 {
			t.Fatalf("切月後舊月總覽不應再重試，實際執行 %d 步", octSteps)
		}
		if novSteps != 1 {
			t.Fatalf("切月後應補做 1 次新月完整刷新，實際執行 %d 次", novSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 11 月", "十一月便當")

		click(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "現金，$-350")
	})

	t.Run("寫入後總覽衝突尚未回傳 UI 時切月停止舊月重試並補做新月完整刷新", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-base-2", "2026-11-05", "十一月拉麵", 100_000)
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		var octSteps, novSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-10" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &octSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					novSteps++
					return real.Step(ctx)
				},
			}
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "oct-write-switch-2",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-12",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月寫入飲",
					Amount:           250_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆寫入，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if octSteps != 1 {
			t.Fatalf("舊月總覽應已執行 1 步，實際 %d", octSteps)
		}

		hr.hold = false
		a.showMonth("2026-11")
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		hr.release(0)
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		if octSteps != 1 {
			t.Fatalf("切月後舊月總覽不應再重試，實際執行 %d 步", octSteps)
		}
		if novSteps != 1 {
			t.Fatalf("切月後應補做 1 次新月完整刷新，實際執行 %d 次", novSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 11 月", "十一月拉麵")

		click(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "現金，$-350")
	})

	t.Run("已被較新完整刷新取代時切月不重複排入新月完整刷新", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-base-3", "2026-11-05", "十一月烏龍麵", 100_000)
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		var octSteps, novSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-10" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &octSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					novSteps++
					return real.Step(ctx)
				},
			}
		}

		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "oct-write-switch-3",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-12",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月被取代寫入",
					Amount:           250_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })

		if !jobs(a).stepDB() {
			t.Fatal("沒有執行寫入與首輪總覽")
		}
		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}

		a.showMonth("2026-11")
		a.reload()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if octSteps != 1 {
			t.Fatalf("舊月總覽不應再重試，實際執行 %d 步", octSteps)
		}
		if novSteps != 1 {
			t.Fatalf("已被較新完整刷新取代時不應重複排入，實際執行 %d 次", novSteps)
		}
		click(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "現金，$-350")
	})

	t.Run("寫入後總覽遇衝突連續切月兩次仍補做最新月完整刷新並更新帳戶餘額", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "dec-base-1", "2026-12-05", "十二月鍋物", 100_000)
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		var octSteps, novSteps, decSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			switch req.Month {
			case "2026-10":
				return scriptedConflict(real, 3, view.ErrVersionConflict, &octSteps, nil)
			case "2026-11":
				return scriptedConflict(real, 3, view.ErrVersionConflict, &novSteps, nil)
			default:
				return &scriptedStep[view.OverviewResult]{
					real: real,
					on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
						decSteps++
						return real.Step(ctx)
					},
				}
			}
		}

		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "oct-write-switch-twice",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-12",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月連切餐",
					Amount:           250_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })

		if !jobs(a).stepDB() {
			t.Fatal("沒有執行寫入與十月首輪總覽")
		}
		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		if octSteps != 1 {
			t.Fatalf("十月總覽應先執行 1 步，實際 %d", octSteps)
		}

		a.showMonth("2026-11")
		for novSteps == 0 && jobs(a).stepDB() {
		}
		if octSteps != 1 {
			t.Fatalf("第一次切月後十月總覽不應再重試，實際執行 %d 步", octSteps)
		}
		if novSteps != 1 {
			t.Fatalf("第一次切月後應執行十一月補刷首輪，實際執行 %d 步", novSteps)
		}

		a.showMonth("2026-12")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if octSteps != 1 || novSteps != 1 {
			t.Fatalf("連續切月後舊月總覽不應再重試：oct=%d nov=%d", octSteps, novSteps)
		}
		if decSteps != 1 {
			t.Fatalf("第二次切月後應補做 1 次十二月完整刷新，實際執行 %d 次", decSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 12 月", "十二月鍋物")

		click(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "現金，$-350")
	})

	t.Run("寫入後被一般完整刷新取代且遇衝突切月仍補做新月完整刷新並更新帳戶餘額", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-base-sup-1", "2026-11-05", "十一月便當", 100_000)
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		var octSteps, novSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-10" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &octSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					novSteps++
					return real.Step(ctx)
				},
			}
		}

		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "oct-write-sup-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-12",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月取代餐",
					Amount:           250_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })

		if !jobs(a).stepDB() {
			t.Fatal("沒有執行寫入與十月首輪總覽")
		}
		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		if octSteps != 1 {
			t.Fatalf("寫入後十月總覽應先執行 1 步，實際 %d", octSteps)
		}

		a.reload()
		for octSteps < 2 && jobs(a).stepDB() {
		}
		if octSteps != 2 {
			t.Fatalf("一般完整刷新應在十月執行 1 步並衝突，實際總計 %d 步", octSteps)
		}

		a.showMonth("2026-11")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if octSteps != 2 {
			t.Fatalf("切月後舊月總覽不應再重試，實際執行 %d 步", octSteps)
		}
		if novSteps != 1 {
			t.Fatalf("切月後應補做 1 次十一月完整刷新，實際執行 %d 次", novSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 11 月", "十一月便當")

		click(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "現金，$-350")
	})

	t.Run("寫入送出後先排入一般完整刷新且遇衝突切月仍補做新月完整刷新並更新帳戶餘額", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-base-sup-2", "2026-11-05", "十一月拉麵", 100_000)
		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		var octSteps, novSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-10" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &octSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					novSteps++
					return real.Step(ctx)
				},
			}
		}

		var writeErr error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      "oct-write-sup-2",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-12",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月預先取代餐",
					Amount:           250_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { writeErr = err })
		a.reload()

		if !jobs(a).stepDB() {
			t.Fatal("沒有執行寫入")
		}
		if writeErr != nil {
			t.Fatalf("寫入失敗：%v", writeErr)
		}
		if octSteps != 0 {
			t.Fatalf("寫入後已被一般完整刷新取代，不應在 writeStep 內讀取總覽，實際 %d", octSteps)
		}
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行取代用的十月一般完整刷新")
		}
		if octSteps != 1 {
			t.Fatalf("一般完整刷新應在十月執行 1 步並衝突，實際 %d", octSteps)
		}

		a.showMonth("2026-11")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if octSteps != 1 {
			t.Fatalf("切月後舊月總覽不應再重試，實際執行 %d 步", octSteps)
		}
		if novSteps != 1 {
			t.Fatalf("切月後應補做 1 次十一月完整刷新，實際執行 %d 次", novSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 11 月", "十一月拉麵")

		click(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "現金，$-350")
	})
}

func TestStartOverviewConflictAbortedByMonthSwitchLoadsAccounts(t *testing.T) {
	seedLedger := func(t *testing.T, dir string, s rules.Settings) string {
		t.Helper()
		seed, err := openBackend(bg, backendConfig{
			env: "test", dir: dir, creds: ksync.NewMemoryCredStore(),
			platform: &fakePlatform{}, now: noon, defaults: &s,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := seed.store.Commit(bg, []rules.Change{
			rules.NewTransaction{TxID: "start-switch-oct", CreatedAt: noon(), Entry: rules.Expense{
				Date: "2026-10-12", Item: "十月啟動便當", SubcategoryID: "lunch", PaymentAccountID: "cash",
				PaymentMethod: rules.MethodCash, Amount: 120_000, Currency: "TWD",
			}},
		}, noon(), rules.Rates{}); err != nil {
			_ = seed.store.Close()
			t.Fatal(err)
		}
		dbPath := seed.dbPath
		if err := seed.store.Close(); err != nil {
			t.Fatal(err)
		}
		return dbPath
	}

	t.Run("啟動首輪總覽衝突後切月仍補做新月完整刷新並載入帳戶", func(t *testing.T) {
		dir := t.TempDir()
		s := entrySettings()
		seedLedger(t, dir, s)

		a := newApp(t, dir)
		a.defaults = &s
		tt := tester(a)
		t.Cleanup(func() {
			if a.back != nil {
				_ = a.back.store.Close()
			}
		})

		var novSteps, octSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-11" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &novSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					octSteps++
					return real.Step(ctx)
				},
			}
		}

		a.start()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行啟動與十一月首輪總覽")
		}
		if novSteps != 1 {
			t.Fatalf("啟動十一月總覽應先執行 1 步，實際 %d", novSteps)
		}

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if novSteps != 1 {
			t.Fatalf("切月後舊啟動總覽不應再重試，實際執行 %d 步", novSteps)
		}
		if octSteps != 1 {
			t.Fatalf("切月後應補做 1 次十月完整刷新，實際執行 %d 次", octSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "十月啟動便當")

		click(t, tt, "帳戶")
		tt.Frame()
		noTexts(t, tt, "讀不到帳戶", "載入中")
		wantTexts(t, tt, "現金，$-120")
	})

	t.Run("開啟失敗重試啟動遇衝突切月維持重試中直到補刷完成並載入帳戶", func(t *testing.T) {
		dir := t.TempDir()
		s := entrySettings()
		dbPath := seedLedger(t, dir, s)

		savedDB := dbPath + ".saved"
		if err := os.Rename(dbPath, savedDB); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dbPath, 0o700); err != nil {
			t.Fatal(err)
		}

		a := newApp(t, dir)
		a.defaults = &s
		tt := tester(a)
		a.start()
		jobs(a).drain()
		t.Cleanup(func() {
			if a.back != nil {
				_ = a.back.store.Close()
			}
		})
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "讀不到這個月的帳", "重試")

		if err := os.Remove(dbPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(savedDB, dbPath); err != nil {
			t.Fatal(err)
		}

		var novSteps, octSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-11" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &novSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					octSteps++
					return real.Step(ctx)
				},
			}
		}

		click(t, tt, "重試")
		tt.Frame()
		if !a.shell.retrying.Peek() {
			t.Fatal("點擊重試後 retrying 應為 true")
		}
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行重開帳本與十一月首輪總覽")
		}
		if novSteps != 1 {
			t.Fatalf("重開首輪總覽應執行 1 步，實際 %d", novSteps)
		}

		a.showMonth("2026-10")
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行被切月中止的舊啟動重試")
		}
		if !a.shell.retrying.Peek() {
			t.Fatal("補刷尚未完成前 retrying 應維持 true")
		}

		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if novSteps != 1 {
			t.Fatalf("切月後舊啟動總覽不應再重試，實際執行 %d 步", novSteps)
		}
		if octSteps != 1 {
			t.Fatalf("切月後應補做 1 次十月完整刷新，實際執行 %d 次", octSteps)
		}
		if a.shell.retrying.Peek() {
			t.Fatal("補刷完成後 retrying 應重置為 false")
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "十月啟動便當")

		click(t, tt, "帳戶")
		tt.Frame()
		noTexts(t, tt, "讀不到帳戶", "載入中")
		wantTexts(t, tt, "現金，$-120")
	})

	t.Run("啟動總覽被一般完整刷新取代且遇衝突切月仍補做新月完整刷新並載入帳戶", func(t *testing.T) {
		dir := t.TempDir()
		s := entrySettings()
		seedLedger(t, dir, s)

		a := newApp(t, dir)
		a.defaults = &s
		tt := tester(a)
		t.Cleanup(func() {
			if a.back != nil {
				_ = a.back.store.Close()
			}
		})

		var novSteps, octSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-11" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &novSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					octSteps++
					return real.Step(ctx)
				},
			}
		}

		a.start()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行啟動與十一月首輪總覽")
		}
		if novSteps != 1 {
			t.Fatalf("啟動十一月總覽應先執行 1 步，實際 %d", novSteps)
		}

		a.reload()
		for novSteps < 2 && jobs(a).stepDB() {
		}
		if novSteps != 2 {
			t.Fatalf("一般完整刷新應在十一月執行 1 步並衝突，實際總計 %d 步", novSteps)
		}

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if novSteps != 2 {
			t.Fatalf("切月後舊月總覽不應再重試，實際執行 %d 步", novSteps)
		}
		if octSteps != 1 {
			t.Fatalf("切月後應補做 1 次十月完整刷新，實際執行 %d 次", octSteps)
		}
		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "十月啟動便當")

		click(t, tt, "帳戶")
		tt.Frame()
		noTexts(t, tt, "讀不到帳戶", "載入中")
		wantTexts(t, tt, "現金，$-120")
	})

	t.Run("帳戶頁重試總覽遇衝突切月仍補做新月完整刷新並恢復帳戶", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "tx-oct-retry", "2026-10-15", "十月重試恢復便當", 140_000)

		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 1, view.ErrVersionConflict, nil, nil)
		}
		a.reload()
		jobs(a).drain()
		tt.Frame()

		tap(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "讀不到帳戶", "帳本正在更新，請稍後重試", "重試")

		var novSteps, octSteps int
		a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			if req.Month == "2026-11" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &novSteps, nil)
			}
			return &scriptedStep[view.OverviewResult]{
				real: real,
				on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					octSteps++
					return real.Step(ctx)
				},
			}
		}

		click(t, tt, "重試")
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行帳戶頁重試的首輪總覽")
		}
		if novSteps != 1 {
			t.Fatalf("重試十一月總覽應先執行 1 步，實際 %d", novSteps)
		}

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		tt.Frame()

		if novSteps != 1 {
			t.Fatalf("切月後舊月重試不應再執行，實際 %d 步", novSteps)
		}
		if octSteps != 1 {
			t.Fatalf("切月後應補做 1 次十月完整刷新，實際 %d 次", octSteps)
		}
		if a.shell.retrying.Peek() {
			t.Fatal("補刷完成後 retrying 應已清除")
		}
		noTexts(t, tt, "讀不到帳戶", "載入中")
		wantTexts(t, tt, "現金，$-140")
	})

	t.Run("較舊序號結算不得清除較新寫入的必完成狀態", func(t *testing.T) {
		var order overviewOrder
		oldSeq := order.Next()
		mark := order.Mark()
		writeSeq, ok := order.claimRequired(mark)
		if !ok || writeSeq <= oldSeq {
			t.Fatalf("claimRequired 應取得較新序號：ok=%v writeSeq=%d oldSeq=%d", ok, writeSeq, oldSeq)
		}
		order.settle(oldSeq)
		if !order.needsCompletion() {
			t.Fatal("較舊序號 settle 不得清除較新寫入的必完成狀態")
		}
		order.settle(writeSeq)
		if order.needsCompletion() {
			t.Fatal("對應寫入序號 settle 後應清除必完成狀態")
		}
	})
}
