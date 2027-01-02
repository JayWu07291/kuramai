package main

import (
	"errors"
	"fmt"
	"image/color"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo/ui"
)

func assertCleanReactivity(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("static effects: %v", s)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned writes: %v", w)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes outside Update: %v", sw)
	}
	if d := tt.DisposedMemos(); len(d) > 0 {
		t.Errorf("disposed memos still in use: %v", d)
	}
}

func assertNoSameKeyRemakes(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for _, r := range tt.Remakes() {
		if r.Cause == ui.RemakeSameKey {
			t.Errorf("%s 的 key 內容沒變卻重建了 %d 個節點", r.At, r.Made)
		}
	}
}

func TestViewsHaveNoUntrackedOrStaticEffects(t *testing.T) {
	a, tt := homeShows(t, screen.Home{})
	click(t, tt, "統計")
	click(t, tt, "帳戶")
	useSettings(a, accountSettings())
	p := accountSettings().PaymentAccounts
	a.state.SetAccounts(view.AccountsData{
		CashAndBank: []view.AccountSummary{{Account: p[0], Balance: -500_000, OpeningDate: "2026-11-01"}, {Account: p[1]}},
		Investment:  []view.AccountSummary{{Account: p[5], Balance: 150_000_000}},
	})
	tt.Frame()
	tap(t, tt, "玉山", "盤點")
	click(t, tt, "關閉")
	click(t, tt, "返回")
	click(t, tt, "新增付款帳戶")
	click(t, tt, "返回")
	click(t, tt, "設定")
	click(t, tt, "首頁")
	click(t, tt, "記一筆")
	useSettings(a, entrySettings())
	tt.Frame()
	hidePad(t, tt)
	click(t, tt, "標籤")
	click(t, tt, "關閉")
	tap(t, tt, "類別和標籤")
	tap(t, tt, "新增", "新增子類別")
	click(t, tt, "返回")
	click(t, tt, "返回")
	a.showToast("已儲存")
	tt.Frame()
	a.state.CameOnline(false)
	a.state.SetSyncState(true, ksync.SyncState{}, 2)
	click(t, tt, "關閉")
	tt.Frame()
	assertCleanReactivity(t, tt.Tester)
	assertNoSameKeyRemakes(t, tt.Tester)
}

func TestReapplyingTheSameStateRemakesNothing(t *testing.T) {
	a, tt := homeShows(t, screen.Home{})
	reapply := func() {
		useSettings(a, entrySettings())
		a.state.SetSyncState(true, ksync.SyncState{SyncedLedgerVersion: 1}, 2)
	}
	reapply()
	for _, tab := range []string{"首頁", "統計", "帳戶", "設定", "記一筆"} {
		click(t, tt, tab)
		tt.Advance(settleTime)
		before := len(tt.Remakes())
		reapply()
		tt.Advance(settleTime)
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() {
				t.Errorf("在「%s」重新套用相同狀態，%s 重建了 %d 個節點（%s）", tab, r.At, r.Made, r.Cause)
			}
		}
	}
	assertCleanReactivity(t, tt.Tester)
}

func TestScreenReaderHearsEveryToastOnce(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	tt.UseScreenReader()
	tt.Frame()
	tt.Announcements()

	heard := func(what string, want ...string) {
		t.Helper()
		if got := tt.Announcements(); !slices.Equal(got, want) {
			t.Errorf("%s念出 %q，要 %q", what, got, want)
		}
	}
	recordLunch(t, a, tt)
	tt.Frame()
	heard("第 1 則通知", "已儲存")

	a.showToast("已完成同步")
	tt.Frame()
	tt.Frame()
	heard("還顯示著時換成第 2 則通知", "已完成同步")

	tt.Advance(toastShown * 3 / 4)
	tt.Announcements()
	a.showToast("已完成同步")
	tt.Frame()
	heard("還顯示著時又來一則相同的通知", "已完成同步")
	tt.Advance(toastShown * 3 / 4)
	wantTexts(t, tt, "已完成同步")

	tt.Advance(toastShown/4 + settleTime)
	noTexts(t, tt, "已完成同步")
	heard("通知消失時")
	a.showToast("已完成同步")
	tt.Advance(settleTime)
	heard("消失後再出現的通知", "已完成同步")
	assertCleanReactivity(t, tt.Tester)
}

func TestBackgroundUpdatesKeepDateFieldDialogAndCategoryMenuOpen(t *testing.T) {
	t.Run("dateField Dialog", func(t *testing.T) {
		a, tt := accountsShown(t)
		tap(t, tt, "玉山", "盤點")
		tap(t, tt, "盤點日 今日 2026/11/12 星期四，選擇日期")
		tt.Advance(settleTime)
		if _, ok := tt.Find("今日"); !ok {
			t.Fatalf("日期選擇器沒有打開：texts %q", tt.Texts())
		}
		p := accountSettings().PaymentAccounts
		a.state.SetAccounts(view.AccountsData{
			CashAndBank: []view.AccountSummary{{Account: p[0], Balance: -600_000, OpeningDate: "2026-11-01"}, {Account: p[1], Balance: 100_000}},
		})
		a.state.SetSyncState(true, ksync.SyncState{SyncedLedgerVersion: 1}, 2)
		tt.Advance(settleTime)
		if _, ok := tt.Find("今日"); !ok {
			t.Errorf("背景更新後 dateField Dialog 被關閉了：texts %q", tt.Texts())
		}
		click(t, tt, "11 月 10 日")
		tt.Advance(settleTime)
		wantTexts(t, tt, "2026/11/10 星期二")
		assertCleanReactivity(t, tt.Tester)
	})

	t.Run("categoryMenu Popover", func(t *testing.T) {
		a, tt := categoriesShown(t, categorySettings())
		tap(t, tt, "飲食的動作")
		tt.Advance(settleTime)
		if _, ok := tt.Find("改名"); !ok {
			t.Fatalf("categoryMenu Popover 沒有打開：texts %q", tt.Texts())
		}
		useSettings(a, categorySettings())
		a.state.SetSyncState(true, ksync.SyncState{SyncedLedgerVersion: 1}, 2)
		tt.Advance(settleTime)
		if _, ok := tt.Find("改名"); !ok {
			t.Errorf("背景更新後 categoryMenu Popover 被關閉了：texts %q", tt.Texts())
		}
		click(t, tt, "改名")
		tt.Frame()
		wantTexts(t, tt, "修改主類別")
		assertCleanReactivity(t, tt.Tester)
	})
}

func assertNoRebuild(t *testing.T, tt *ui.Tester, what string, act func()) int {
	t.Helper()
	before := tt.Stats()
	act()
	tt.Frame()
	after := tt.Stats()
	if delta := after.Made - before.Made; delta != 0 {
		t.Errorf("%s重建了 %d 個節點，要為 0", what, delta)
	}
	return after.Bindings - before.Bindings
}

func TestCalculatorOperatorRoundedBoxInterpolatesColor(t *testing.T) {
	a := offlineApp(t)
	th := screen.DefaultThemeStore()
	th.Appearance = screen.AppearanceDark
	a.state.ThemeState.Themes.Set(th)
	tt := tester(a)
	click(t, tt, "記一筆")
	useSettings(a, entrySettings())
	tt.Advance(settleTime)

	r, ok := tt.Find("+")
	if !ok {
		t.Fatal("找不到計算機「+」鍵")
	}
	sample := func() color.RGBA {
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 402
		return img.RGBAAt(int((r.X+r.W/2)*sc), int((r.Y+6)*sc))
	}
	before := sample()
	if err := tt.Click("+"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(75 * time.Millisecond)
	mid := sample()
	tt.Advance(300 * time.Millisecond)
	after := sample()

	if before == after {
		t.Fatalf("點擊「+」前後顏色相同：%v", before)
	}
	if mid == before || mid == after {
		t.Errorf("過渡中段顏色 %v 沒有插值（點擊前 %v、結束後 %v）", mid, before, after)
	}
	assertCleanReactivity(t, tt.Tester)
}

func TestDigitPressDoesNotRebuildGridScrollOrSubcategoryCells(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	click(t, tt, "記一筆")
	s := entrySettings()
	for i := range 40 {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: fmt.Sprint("s", i), CategoryID: "food", Kind: rules.KindExpense, Name: fmt.Sprint("點心", i)})
	}
	useSettings(a, s)
	tt.Advance(settleTime)

	tt.Scroll(ui.Point{X: 200, Y: 200}, 0, 240)
	tt.Frame()
	cellBefore, ok := tt.Find("點心10")
	if !ok {
		t.Fatal("捲動後找不到子類別格「點心10」")
	}

	assertNoRebuild(t, tt.Tester, "按數字鍵「5」", func() {
		if err := tt.Click("5"); err != nil {
			t.Fatal(err)
		}
	})
	cellAfter, ok := tt.Find("點心10")
	if !ok || cellAfter.Y != cellBefore.Y {
		t.Errorf("按數字鍵「5」後子類別格位置從 %v 變成 %v（found=%v）", cellBefore.Y, cellAfter.Y, ok)
	}
	wantTexts(t, tt, "$5")
	assertCleanReactivity(t, tt.Tester)
}

func TestSingleSelectGridsSwitchWithoutRemounting(t *testing.T) {
	t.Run("subcategoryGrid", func(t *testing.T) {
		switchSub := func(extra int) int {
			a := offlineApp(t)
			tt := tester(a)
			click(t, tt, "記一筆")
			s := entrySettings()
			for i := range extra {
				s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: fmt.Sprint("s", i), CategoryID: "food", Kind: rules.KindExpense, Name: fmt.Sprint("點心", i)})
			}
			useSettings(a, s)
			tt.Advance(settleTime)
			bindings := assertNoRebuild(t, tt.Tester, "subcategoryGrid 切換選取", func() {
				if err := tt.Click("晚餐"); err != nil {
					t.Fatal(err)
				}
			})
			if !access(t, tt, "晚餐").Checked || access(t, tt, "午餐").Checked {
				t.Error("subcategoryGrid 選取狀態沒有切到晚餐")
			}
			assertCleanReactivity(t, tt.Tester)
			return bindings
		}
		few, many := switchSub(0), switchSub(40)
		if many != few {
			t.Errorf("subcategoryGrid 增加 40 個子類別後，切換選取從 %d 次綁定增為 %d 次，沒有只喚醒 2 格", few, many)
		}
	})

	t.Run("swatches and icons", func(t *testing.T) {
		_, tt := categoriesShown(t, categorySettings())
		tap(t, tt, "午餐")
		tt.Advance(settleTime)

		swatchBindings := assertNoRebuild(t, tt.Tester, "swatches 切換選取", func() {
			if err := tt.Click("顏色 4"); err != nil {
				t.Fatal(err)
			}
		})
		if swatchBindings > 16 {
			t.Errorf("swatches 切換選取執行了 %d 次綁定，超過只喚醒 2 格的範圍", swatchBindings)
		}
		if !access(t, tt, "顏色 4").Checked {
			t.Error("swatches 沒有選到顏色 4")
		}

		iconBindings := assertNoRebuild(t, tt.Tester, "icons 切換選取", func() {
			if err := tt.Click("圖示 coffee"); err != nil {
				t.Fatal(err)
			}
		})
		if iconBindings > 16 {
			t.Errorf("icons 切換選取執行了 %d 次綁定，超過只喚醒 2 格的範圍", iconBindings)
		}
		if !access(t, tt, "圖示 coffee").Checked {
			t.Error("icons 沒有選到圖示 coffee")
		}
		assertCleanReactivity(t, tt.Tester)
	})

	t.Run("monthGrid", func(t *testing.T) {
		a := offlineApp(t)
		picked := ui.NewSignal("2026-11-12")
		noteReads := 0
		tt := ui.NewTester(func() {
			a.initSignals()
			a.monthGrid("2026-11", picked.Get, func() string { return today }, picked.Set, dayCell{
				row: calendarRow, size: calendarDot,
				width: func() float32 { return 360 },
				note: func(date string) screen.Money {
					noteReads++
					if date == "2026-11-11" {
						return screen.Money{Text: "-180", Tone: screen.ToneExpense}
					}
					return screen.Money{}
				},
				off: func(date string) bool { return date > today },
			})
		}, 402, 400)
		tt.Advance(settleTime)
		readsBefore := noteReads
		bindings := assertNoRebuild(t, tt, "monthGrid 切換選取", func() {
			if err := tt.Click("11 月 11 日，-180"); err != nil {
				t.Fatal(err)
			}
		})
		if bindings > 20 {
			t.Errorf("monthGrid 切換選取執行了 %d 次綁定，超過只喚醒 2 格的範圍", bindings)
		}
		if delta := noteReads - readsBefore; delta != 0 {
			t.Errorf("monthGrid 切換選取時觸發了 %d 次 note 重算，要為 0", delta)
		}
		if !tt.Checked("11 月 11 日，-180") || tt.Checked("11 月 12 日") {
			t.Error("monthGrid 選取狀態沒有切到 11 月 11 日")
		}
		assertCleanReactivity(t, tt)
	})

	t.Run("monthCells", func(t *testing.T) {
		a := offlineApp(t)
		a.initSignals()
		a.home.pickYear.Set(2026)
		tt := ui.NewTester(func() {
			a.monthCells(ui.Current())
		}, 402, 300)
		tt.Advance(settleTime)
		bindings := assertNoRebuild(t, tt, "monthCells 切換選取", func() {
			if err := tt.Click("10 月"); err != nil {
				t.Fatal(err)
			}
		})
		if bindings > 20 {
			t.Errorf("monthCells 切換選取執行了 %d 次綁定，超過只喚醒 2 格的範圍", bindings)
		}
		if !tt.Checked("10 月") || tt.Checked("11 月") {
			t.Error("monthCells 選取狀態沒有切到 10 月")
		}
		assertCleanReactivity(t, tt)
	})
}

func TestFailedSaleCostIsRequestedAgainAfterRetry(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "元大證券", "賣出")
	tt.Frame()
	trial := screen.SaleTrial{AccountDateKey: screen.AccountDateKey{AccountID: "yuanta", Date: today}}
	a.state.SellCostRead(trial, 0, errors.New("disk I/O"))
	tt.Frame()
	tap(t, tt, "1", "0", "0", "OK", "8", "0")
	before := len(jobs(a).jobs)
	tap(t, tt, "OK")
	tt.Frame()
	wantTexts(t, tt, "還沒讀到賣出日的成本，請稍後再試")
	if got := len(jobs(a).jobs) - before; got != 1 {
		t.Errorf("賣出成本重試後送出 %d 個請求，要 1 個", got)
	}
	assertCleanReactivity(t, tt.Tester)
}

func TestDayRolloverRequestsTodayRatesAgain(t *testing.T) {
	a, tt := accountsShown(t)
	before := len(jobs(a).jobs)
	a.state.Reopen("2026-11-13")
	tt.Frame()
	if got := len(jobs(a).jobs) - before; got == 0 {
		t.Error("跨日後沒有重新請求外幣當日匯率")
	}
	assertCleanReactivity(t, tt.Tester)
}
