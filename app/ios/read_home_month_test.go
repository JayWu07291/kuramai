package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	ksync "github.com/JayWu07291/kuramai/sync"
)

type scriptedStep[T any] struct {
	real  readStep[T]
	steps int
	on    func(ctx context.Context, n int, real readStep[T]) (T, bool, error)
}

func (s *scriptedStep[T]) Step(ctx context.Context) (T, bool, error) {
	s.steps++
	return s.on(ctx, s.steps, s.real)
}

type ctxDBRunner struct {
	*testRunner
	ctx func() context.Context
}

func (r *ctxDBRunner) doDB(work func(ctx context.Context), then func()) {
	r.jobs = append(r.jobs, testJob{net: false, run: func() {
		work(r.ctx())
		then()
	}})
}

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
	a.monthOp = func(store *ledger.Store, req view.MonthRequest) readStep[view.MonthResult] {
		created++
		return &scriptedStep[view.MonthResult]{
			real: store.StartMonthRead(req),
			on: func(ctx context.Context, n int, real readStep[view.MonthResult]) (view.MonthResult, bool, error) {
				stepCalls++
				if n == 1 {
					order = append(order, "month-step-1")
					return view.MonthResult{}, true, view.ErrVersionConflict
				}
				order = append(order, "month-step-2")
				return real.Step(ctx)
			},
		}
	}

	a.showMonth("2026-10")
	a.run.doDB(func(ctx context.Context) {
		order = append(order, "queued-write")
		if _, err := a.back.store.Commit(ctx, []rules.Change{
			rules.NewTransaction{TxID: "queued-oct", CreatedAt: noon(), Entry: rules.Expense{
				Date: "2026-10-18", Item: "排隊寫入拉麵", SubcategoryID: "lunch",
				PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 220_000, Currency: "TWD",
			}},
		}, noon(), rules.Rates{}); err != nil {
			t.Errorf("排隊寫入失敗：%v", err)
		}
	}, func() {})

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
	if created != 1 || stepCalls != 2 {
		t.Fatalf("應共用同一個 ReadOp 且只執行 2 步：created=%d stepCalls=%d", created, stepCalls)
	}
	wantOrder := []string{"month-step-1", "queued-write", "month-step-2"}
	if len(order) != len(wantOrder) || order[0] != wantOrder[0] || order[1] != wantOrder[1] || order[2] != wantOrder[2] {
		t.Fatalf("排程順序 = %v，要 %v", order, wantOrder)
	}
}

func TestMonthSwitchObeysRetryFlagExhaustionAndManualRetry(t *testing.T) {
	t.Run("retry=false 立即停止不自行重試", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		var steps int
		a.monthOp = func(store *ledger.Store, req view.MonthRequest) readStep[view.MonthResult] {
			return &scriptedStep[view.MonthResult]{
				real: store.StartMonthRead(req),
				on: func(ctx context.Context, n int, real readStep[view.MonthResult]) (view.MonthResult, bool, error) {
					steps++
					return view.MonthResult{}, false, view.ErrVersionConflict
				},
			}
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

	t.Run("四輪衝突用盡後顯示錯誤並可手動重試恢復", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "oct-recover", "2026-10-12", "十月恢復便當", 150_000)

		var steps int
		a.monthOp = func(store *ledger.Store, req view.MonthRequest) readStep[view.MonthResult] {
			return &scriptedStep[view.MonthResult]{
				real: store.StartMonthRead(req),
				on: func(ctx context.Context, n int, real readStep[view.MonthResult]) (view.MonthResult, bool, error) {
					steps++
					return view.MonthResult{}, n < ledger.MaxReadAttempts, view.ErrVersionConflict
				},
			}
		}

		a.showMonth("2026-10")
		for round := 1; round < ledger.MaxReadAttempts; round++ {
			if !jobs(a).stepDB() {
				t.Fatalf("第 %d 輪沒有排入工作", round)
			}
			tt.Frame()
			wantTexts(t, tt, "載入中")
			noTexts(t, tt, "讀不到這個月的帳")
		}
		if !jobs(a).stepDB() {
			t.Fatal("第 4 輪沒有排入工作")
		}
		if jobs(a).dbQueued() != 0 {
			t.Fatalf("第 4 輪用盡後不應再排入重試，佇列剩 %d", jobs(a).dbQueued())
		}
		tt.Frame()
		tt.Advance(settleTime)

		if steps != ledger.MaxReadAttempts {
			t.Fatalf("實際執行 %d 輪，要 %d 輪", steps, ledger.MaxReadAttempts)
		}
		noTexts(t, tt, "載入中")
		wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")

		a.monthOp = nil
		click(t, tt, "重試")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		noTexts(t, tt, "載入中", "讀不到這個月的帳")
		wantTexts(t, tt, "2026 年 10 月", "十月恢復便當")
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
		a.monthOp = func(store *ledger.Store, req view.MonthRequest) readStep[view.MonthResult] {
			return &scriptedStep[view.MonthResult]{
				real: store.StartMonthRead(req),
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
		a.monthOp = func(store *ledger.Store, req view.MonthRequest) readStep[view.MonthResult] {
			calls++
			id := calls
			return &scriptedStep[view.MonthResult]{
				real: store.StartMonthRead(req),
				on: func(ctx context.Context, n int, real readStep[view.MonthResult]) (view.MonthResult, bool, error) {
					if id == 1 {
						return view.MonthResult{}, false, errors.New("stale oct boom")
					}
					return real.Step(ctx)
				},
			}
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
		noTexts(t, tt, "讀不到這個月的帳", "stale oct boom")

		hr.release(0)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "十月正常拉麵")
		noTexts(t, tt, "讀不到這個月的帳", "stale oct boom")
	})

	t.Run("過期切月衝突不重試也不覆蓋新月份", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "sep-conflict-ok", "2026-09-10", "九月便當", 90_000)
		commitExpense(t, a, "oct-conflict-old", "2026-10-12", "十月衝突", 100_000)

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr

		var octSteps int
		a.monthOp = func(store *ledger.Store, req view.MonthRequest) readStep[view.MonthResult] {
			if req.Month == "2026-10" {
				return &scriptedStep[view.MonthResult]{
					real: store.StartMonthRead(req),
					on: func(ctx context.Context, n int, real readStep[view.MonthResult]) (view.MonthResult, bool, error) {
						octSteps++
						return view.MonthResult{}, true, view.ErrVersionConflict
					},
				}
			}
			return store.StartMonthRead(req)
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
	a, tt := startedApp(t, func(*app) {})

	stateFile := filepath.Join(a.dataDir, a.about.channel+".sync_state.json")
	_ = os.Remove(stateFile)
	if err := os.Mkdir(stateFile, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(stateFile) })

	var created int
	var stepCalls int
	var order []string
	a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
		created++
		return &scriptedStep[view.OverviewResult]{
			real: store.StartOverviewRead(req),
			on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
				stepCalls++
				if n == 1 {
					order = append(order, "overview-step-1")
					return view.OverviewResult{}, true, view.ErrVersionConflict
				}
				order = append(order, "overview-step-2")
				return real.Step(ctx)
			},
		}
	}

	a.state.ShowMonth("2026-11")
	tt.Frame()
	wantTexts(t, tt, "載入中")

	a.reload()
	a.run.doDB(func(ctx context.Context) {
		order = append(order, "queued-write")
		if _, err := a.back.store.Commit(ctx, []rules.Change{
			rules.NewTransaction{TxID: "queued-nov", CreatedAt: noon(), Entry: rules.Expense{
				Date: "2026-11-08", Item: "排隊便當", SubcategoryID: "lunch",
				PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 160_000, Currency: "TWD",
			}},
		}, noon(), rules.Rates{}); err != nil {
			t.Errorf("排隊寫入失敗：%v", err)
		}
	}, func() {})

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行首頁首輪讀取")
	}
	tt.Frame()
	wantTexts(t, tt, "載入中")
	noTexts(t, tt, "讀不到這個月的帳")
	if got := jobs(a).dbQueued(); got != 2 {
		t.Fatalf("衝突重排後佇列應有排隊寫入與重試共 2 筆，實際 %d", got)
	}

	if err := os.Remove(stateFile); err != nil {
		t.Fatal(err)
	}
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
	if created != 1 || stepCalls != 2 {
		t.Fatalf("應共用同一個 ReadOp 且只執行 2 步：created=%d stepCalls=%d", created, stepCalls)
	}
	wantOrder := []string{"overview-step-1", "queued-write", "overview-step-2"}
	if len(order) != len(wantOrder) || order[0] != wantOrder[0] || order[1] != wantOrder[1] || order[2] != wantOrder[2] {
		t.Fatalf("排程順序 = %v，要 %v", order, wantOrder)
	}
}

func TestOverviewObeysRetryFlagExhaustionAndManualRetry(t *testing.T) {
	t.Run("retry=false 立即停止不自行重試", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		var steps int
		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					steps++
					return view.OverviewResult{}, false, view.ErrVersionConflict
				},
			}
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

	t.Run("四輪衝突用盡後手動重試期間按鈕維持不可按直到成功", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-recover", "2026-11-05", "重試恢復便當", 130_000)

		var steps int
		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					steps++
					return view.OverviewResult{}, n < ledger.MaxReadAttempts, view.ErrVersionConflict
				},
			}
		}

		a.state.ShowMonth("2026-11")
		a.reload()
		for round := 1; round < ledger.MaxReadAttempts; round++ {
			if !jobs(a).stepDB() {
				t.Fatalf("第 %d 輪沒有排入工作", round)
			}
			tt.Frame()
			wantTexts(t, tt, "載入中")
			noTexts(t, tt, "讀不到這個月的帳")
		}
		if !jobs(a).stepDB() {
			t.Fatal("第 4 輪沒有排入工作")
		}
		if jobs(a).dbQueued() != 0 {
			t.Fatalf("第 4 輪用盡後不應再排入重試，佇列剩 %d", jobs(a).dbQueued())
		}
		tt.Frame()
		tt.Advance(settleTime)

		if steps != ledger.MaxReadAttempts {
			t.Fatalf("實際執行 %d 輪，要 %d 輪", steps, ledger.MaxReadAttempts)
		}
		noTexts(t, tt, "載入中")
		wantTexts(t, tt, "讀不到這個月的帳", "帳本正在更新，請稍後重試", "重試")
		if access(t, tt, "重試").Disabled {
			t.Fatal("重試用盡後，「重試」按鈕應可按")
		}

		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					if n == 1 {
						return view.OverviewResult{}, true, view.ErrVersionConflict
					}
					return real.Step(ctx)
				},
			}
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
	})
}

func TestOverviewSupersedeAndCancelStopRescheduling(t *testing.T) {
	t.Run("新的完整刷新會取代舊的重試刷新", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "nov-new", "2026-11-06", "最新便當", 140_000)

		var opCalls int
		var oldSteps int
		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			opCalls++
			id := opCalls
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					if id == 1 {
						oldSteps++
						return view.OverviewResult{}, true, view.ErrVersionConflict
					}
					return real.Step(ctx)
				},
			}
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
		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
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

func TestWriteStepAndStartShareSingleOverviewReadOp(t *testing.T) {
	t.Run("寫入後內嵌讀取遇衝突沿用同一個 ReadOp", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})

		var created int
		var steps int
		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			created++
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					steps++
					if n == 1 {
						return view.OverviewResult{}, true, view.ErrVersionConflict
					}
					return real.Step(ctx)
				},
			}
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
		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			created++
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					steps++
					if n == 1 {
						return view.OverviewResult{}, true, view.ErrVersionConflict
					}
					return real.Step(ctx)
				},
			}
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
	a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
		return &scriptedStep[view.OverviewResult]{
			real: store.StartOverviewRead(req),
			on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
				steps++
				return view.OverviewResult{}, n < ledger.MaxReadAttempts, view.ErrVersionConflict
			},
		}
	}

	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	if steps != ledger.MaxReadAttempts {
		t.Fatalf("完整刷新衝突上限應為 %d 輪，實際 %d 輪", ledger.MaxReadAttempts, steps)
	}
	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")

	a.overviewOp = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "總支出", "$100", "飲食")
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
		wantTexts(t, tt, "讀不到這個月的帳")
	})

	t.Run("非衝突帳本錯誤不讓統計頁失敗", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "st-disk-err", "2026-11-05", "統計便當", 100_000)

		click(t, tt, "統計")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "總支出", "$100", "飲食")

		a.overviewOp = func(store *ledger.Store, req view.OverviewRequest) readStep[view.OverviewResult] {
			return &scriptedStep[view.OverviewResult]{
				real: store.StartOverviewRead(req),
				on: func(ctx context.Context, n int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
					return view.OverviewResult{}, false, errors.New("overview disk error")
				},
			}
		}

		a.reload()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		noTexts(t, tt, "讀不到統計")
		wantTexts(t, tt, "總支出", "$100", "飲食")
		click(t, tt, "首頁")
		tt.Frame()
		wantTexts(t, tt, "讀不到這個月的帳", "overview disk error")
	})
}
