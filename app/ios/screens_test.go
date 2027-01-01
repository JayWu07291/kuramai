package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

const screensEnv = "KURAMAI_SCREENS"

type still struct {
	name string
	open func(t *testing.T) *appTester
}

type motionStrip struct {
	name string
	open func(t *testing.T) *appTester
	act  string
}

const testerFrame = 16 * time.Millisecond

var motionFrames = []time.Duration{0, 105 * time.Millisecond, 210 * time.Millisecond, 315 * time.Millisecond, 420 * time.Millisecond}

func screenHome(t *testing.T) *appTester {
	day := screen.HomeDay{Date: "2026-11-11", Label: "11/11 星期三", Rows: []screen.HomeRow{
		{Key: "lunch", Title: "小籠包", Detail: "現金", Icon: "soup", Amount: shown("$-180")},
		{Key: "exchange", Title: "換日圓", Detail: "玉山 → 現金（JPY）", Transfer: true, Amount: shown("¥50,000"), HomeNote: "≈ NT$14,500"},
	}}
	h := totals()
	h.Days = []screen.HomeDay{day}
	_, tt := homeShows(t, h)
	return tt
}

func screenLedgerHome(t *testing.T) *appTester {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	m := calendarMonth()
	m.Income, m.Net = 540_000, 360_000
	a.state.SetHomeMonth(m)
	a.state.SetStreak(view.StreakInfo{Days: 5, RecordedToday: true})
	a.state.SetBudget(view.BudgetStatus{Month: "2026-11", TotalLimit: 10_000_000, TotalSpent: 8_500_000, Remaining: 1_500_000, DailyAvailable: 78_000})
	return tester(a)
}

func screenApp(t *testing.T) *appTester { return tester(offlineApp(t)) }

func screenTab(name string) func(t *testing.T) *appTester {
	return func(t *testing.T) *appTester {
		tt := screenApp(t)
		tap(t, tt, name)
		return tt
	}
}

func screenEntry(t *testing.T, steps ...string) *appTester {
	_, tt := entryApp(t)
	hidePad(t, tt)
	tap(t, tt, steps...)
	return tt
}

func screenMerchantPage(t *testing.T, chosen ...string) *appTester {
	a := offlineApp(t)
	tt := tester(a)
	tap(t, tt, "記一筆")
	a.state.ApplySettings(prefillSettings(), rules.Uses{}, rules.MerchantTagUses{
		Merchants: rules.Uses{Counts: map[string]int{"bakery": 2, "seven": 1}},
		MerchantLast: map[string]rules.Prefill{
			"bakery": {SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "可頌"},
			"seven":  {SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash},
		},
	})
	hidePad(t, tt)
	tap(t, tt, append(chosen, "店家")...)
	return tt
}

func screenCategories(t *testing.T, steps ...string) *appTester {
	_, tt := categoriesShown(t, categorySettings())
	tap(t, tt, steps...)
	return tt
}

func screenAccounts(t *testing.T, steps ...string) *appTester {
	_, tt := accountsShown(t)
	tap(t, tt, steps...)
	return tt
}

func screenStats(t *testing.T, steps ...string) *appTester {
	a, tt := statsShown(t)
	for _, step := range steps {
		tap(t, tt, step)
		jobs(a).drain()
		tt.Frame()
	}
	return tt
}

func screenBudget(t *testing.T) *appTester {
	a, tt := startedApp(t, func(*app) {})
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveBudget{Budget: rules.Budget{Total: 500_000, ByCategory: map[string]int64{"food": 400_000}}},
		spend("l1", "2026-11-03", "lunch", "", 420_000),
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	jobs(a).drain()
	tap(t, tt, "設定", "預算")
	jobs(a).drain()
	tt.Frame()
	return tt
}

func recurringRules() []rules.RecurringRule {
	return []rules.RecurringRule{
		{ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "esun", PaymentMethod: rules.MethodRemit, Item: "房租",
			Amount: 15_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5}, StartDate: "2026-01-05",
			EndKind: rules.EndNever, LastGenerated: "2026-11-05", GeneratedCount: 11},
		{ID: "salary", Kind: rules.KindIncome, SubcategoryID: "salary", AccountID: "esun", Amount: 50_000_000, Currency: "TWD",
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{25}, StartDate: "2026-11-25", EndKind: rules.EndCount, EndCount: 6},
		{ID: "save", Kind: rules.KindTransfer, AccountID: "cash", ToAccountID: "esun", Item: "存錢", Amount: 1_000_000, Currency: "TWD",
			Freq: rules.FreqWeekly, Interval: 2, Weekdays: []int{1, 4}, StartDate: "2026-11-02", EndKind: rules.EndNever, Stopped: true},
	}
}

func screenRecurring(t *testing.T, list ...rules.RecurringRule) *appTester {
	a := offlineApp(t)
	s := entrySettings()
	s.RecurringRules = list
	useSettings(a, s)
	tt := tester(a)
	tap(t, tt, "設定", "定期交易")
	return tt
}

func screenThemes(t *testing.T, steps ...string) *appTester {
	_, tt := themeApp(t)
	tap(t, tt, steps...)
	return tt
}

func screenSync(t *testing.T, setup func(t *testing.T) (*app, *appTester), steps ...string) *appTester {
	a, tt := setup(t)
	openSyncPage(t, a, tt)
	for _, step := range steps {
		tap(t, tt, step)
		jobs(a).drain()
		tt.Frame()
	}
	return tt
}

func unpairedSetup(t *testing.T) (*app, *appTester) { return startedApp(t, func(*app) {}) }

func pairedSetup(t *testing.T) (*app, *appTester) {
	a, tt, _, _ := syncedWithTwoSnapshots(t)
	recordLunch(t, a, tt)
	return a, tt
}

func unknownSetup(t *testing.T) (*app, *appTester) {
	a, tt := pairedSetup(t)
	breakStateFile(t, a)
	reloaded(a, tt)
	return a, tt
}

func syncStills() []still {
	return []still{
		{"sync-unpaired", func(t *testing.T) *appTester { return screenSync(t, unpairedSetup) }},
		{"sync-paste-sheet", func(t *testing.T) *appTester {
			return screenSync(t, unpairedSetup, "從剪貼簿貼上配對碼", "配對並清空剪貼簿")
		}},
		{"sync-camera", func(t *testing.T) *appTester { return screenSync(t, unpairedSetup, "掃描 QR code 配對") }},
		{"sync-paired", func(t *testing.T) *appTester { return screenSync(t, pairedSetup) }},
		{"sync-unpair-dialog", func(t *testing.T) *appTester { return screenSync(t, pairedSetup, "解除配對") }},
		{"sync-snapshots", func(t *testing.T) *appTester { return screenSync(t, pairedSetup, "歷史快照還原") }},
		{"sync-snapshot-sheet", func(t *testing.T) *appTester { return screenSync(t, pairedSetup, "歷史快照還原", "#000001") }},
		{"sync-snapshot-old-key", func(t *testing.T) *appTester {
			_, creds := cloud(t)
			pcPushesLunch(t, creds)
			a, tt := pairedApp(t, creds)
			if _, err := a.back.coord.RotateKey(bg, "", ""); err != nil {
				t.Fatal(err)
			}
			a.reload()
			jobs(a).drain()
			return screenSync(t, func(*testing.T) (*app, *appTester) { return a, tt }, "歷史快照還原", "#000001")
		}},
		{"sync-divergence", func(t *testing.T) *appTester { _, tt, _ := divergedApp(t); return tt }},
		{"sync-unknown", func(t *testing.T) *appTester { return screenSync(t, unknownSetup) }},
		{"sync-unknown-cold", func(t *testing.T) *appTester {
			return screenSync(t, func(t *testing.T) (*app, *appTester) {
				return startedApp(t, func(a *app) { a.creds = &lockableCreds{CredStore: a.creds, locked: true} })
			})
		}},
		{"sync-unknown-unpaired", func(t *testing.T) *appTester {
			return screenSync(t, func(t *testing.T) (*app, *appTester) {
				a, tt := unpairedSetup(t)
				breakStateFile(t, a)
				reloaded(a, tt)
				return a, tt
			})
		}},
		{"settings-unknown", func(t *testing.T) *appTester {
			_, tt := unknownSetup(t)
			tap(t, tt, "設定")
			return tt
		}},
		{"home-unknown-banner", func(t *testing.T) *appTester { _, tt := unknownSetup(t); return tt }},
		{"home-auth-banner", func(t *testing.T) *appTester {
			srv, creds := cloud(t)
			srv.SetAccessKeyID("rotated-access")
			_, tt := pairedApp(t, creds)
			return tt
		}},
		{"home-offline-banner", func(t *testing.T) *appTester {
			_, creds := cloud(t)
			a, tt := startedApp(t, func(a *app) {
				_ = a.creds.Save(creds)
				setOffline(a)
			})
			recordLunch(t, a, tt)
			return tt
		}},
	}
}

func stills() []still {
	return append(baseStills(), syncStills()...)
}

func baseStills() []still {
	return []still{
		{"home", screenHome},
		{"home-ledger", screenLedgerHome},
		{"home-loading", func(t *testing.T) *appTester { return tester(offlineApp(t)) }},
		{"home-empty-month", func(t *testing.T) *appTester {
			a := offlineApp(t)
			useSettings(a, entrySettings())
			a.state.SetHomeMonth(view.HomeMonthData{Month: "2026-11"})
			return tester(a)
		}},
		{"home-error", func(t *testing.T) *appTester {
			a := offlineApp(t)
			useSettings(a, entrySettings())
			a.state.SetHomeMonth(view.HomeMonthData{Month: "2026-11", MissingSub: true})
			return tester(a)
		}},
		{"home-budget", func(t *testing.T) *appTester {
			tt := screenLedgerHome(t)
			tap(t, tt, "月結餘 $360，點一下切換到預算")
			return tt
		}},
		{"home-month-panel", func(t *testing.T) *appTester { tt := screenHome(t); openMonths(t, tt); return tt }},
		{"home-calendar", func(t *testing.T) *appTester {
			tt := screenLedgerHome(t)
			tap(t, tt, "切換到月曆", "11 月 11 日，-180")
			return tt
		}},
		{"home-search", func(t *testing.T) *appTester { tt := screenHome(t); tap(t, tt, "搜尋"); return tt }},
		{"stats-loading", screenTab("統計")},
		{"stats", func(t *testing.T) *appTester { return screenStats(t) }},
		{"stats-bars", func(t *testing.T) *appTester { return screenStats(t, "改看長條圖") }},
		{"stats-income", func(t *testing.T) *appTester { return screenStats(t, "收入") }},
		{"stats-balance", func(t *testing.T) *appTester { return screenStats(t, "結餘") }},
		{"stats-six-months", func(t *testing.T) *appTester { return screenStats(t, "近 6 個月") }},
		{"stats-category", func(t *testing.T) *appTester { return screenStats(t, "飲食 $420") }},
		{"stats-list", func(t *testing.T) *appTester { return screenStats(t, "飲食 $420", "晚餐 $300") }},
		{"stats-merchants", func(t *testing.T) *appTester { return screenStats(t, "全部店家") }},
		{"stats-range-sheet", func(t *testing.T) *appTester { return screenStats(t, "自訂") }},
		{"stats-budget-empty", func(t *testing.T) *appTester { return screenStats(t, "預算") }},
		{"stats-budget-form", func(t *testing.T) *appTester { return screenStats(t, "預算", "設定預算") }},
		{"stats-budget-form-focus", func(t *testing.T) *appTester { return screenStats(t, "預算", "設定預算", "飲食的預算") }},
		{"budget-page", screenBudget},
		{"accounts", func(t *testing.T) *appTester { return screenAccounts(t) }},
		{"accounts-loading", func(t *testing.T) *appTester {
			a := offlineApp(t)
			a.state.Open(screen.TabAccounts)
			return tester(a)
		}},
		{"account-form", func(t *testing.T) *appTester { return screenAccounts(t, "新增付款帳戶") }},
		{"accounts-archived", func(t *testing.T) *appTester { return screenAccounts(t, "已封存，1") }},
		{"account-page", func(t *testing.T) *appTester { return screenAccounts(t, "現金，$-500") }},
		{"account-settings", func(t *testing.T) *appTester { return screenAccounts(t, "玉山", "帳戶設定") }},
		{"account-count", func(t *testing.T) *appTester { return screenAccounts(t, "玉山", "盤點") }},
		{"account-sell", func(t *testing.T) *appTester { return screenAccounts(t, "元大證券", "賣出") }},
		{"settings", screenTab("設定")},
		{"recurring-empty", func(t *testing.T) *appTester { return screenRecurring(t) }},
		{"recurring-list", func(t *testing.T) *appTester { return screenRecurring(t, recurringRules()...) }},
		{"recurring-form", func(t *testing.T) *appTester {
			tt := screenRecurring(t, recurringRules()...)
			tap(t, tt, "房租，每月 5 日，下一筆 12/5")
			return tt
		}},
		{"recurring-form-pad", func(t *testing.T) *appTester {
			tt := screenRecurring(t)
			tap(t, tt, "新增定期交易", "金額 輸入金額", "6", "0")
			return tt
		}},
		{"recurring-form-weekly", func(t *testing.T) *appTester {
			tt := screenRecurring(t)
			tap(t, tt, "新增定期交易", "每週", "次數")
			return tt
		}},
		{"recurring-form-stop", func(t *testing.T) *appTester {
			tt := screenRecurring(t, recurringRules()...)
			tap(t, tt, "房租，每月 5 日，下一筆 12/5", "停止")
			tt.Scroll(ui.Point{X: 200, Y: 400}, 0, 2000)
			return tt
		}},
		{"recurring-schedule", func(t *testing.T) *appTester {
			tt := screenRecurring(t, recurringRules()...)
			tap(t, tt, "房租，每月 5 日，下一筆 12/5", "下一次 2026/12/05 星期六，看之後的排定日")
			return tt
		}},
		{"recurring-past-dialog", func(t *testing.T) *appTester {
			tt := screenRecurring(t)
			tap(t, tt, "新增定期交易", "金額 輸入金額", "1", "2", "0", "OK")
			tt.Advance(settleTime)
			tap(t, tt, "前一天", "前一天", "新增")
			return tt
		}},
		{"theme-page", func(t *testing.T) *appTester { _, tt := themeApp(t); return tt }},
		{"theme-picker", func(t *testing.T) *appTester { return screenThemes(t, "深色模式：蔚藍漂流") }},
		{"theme-picker-custom", func(t *testing.T) *appTester {
			return screenThemes(t, "深色模式：蔚藍漂流", "新增深色主題", "儲存並套用")
		}},
		{"theme-editor", func(t *testing.T) *appTester {
			return screenThemes(t, "深色模式：蔚藍漂流", "新增深色主題")
		}},
		{"theme-editor-light", func(t *testing.T) *appTester {
			return screenThemes(t, "淺色", "淺色模式：藍調", "新增淺色主題")
		}},
		{"theme-editor-warning", func(t *testing.T) *appTester {
			tt := screenThemes(t, "深色模式：蔚藍漂流", "新增深色主題")
			retype(t, tt, "次要文字的色碼", "33444a")
			tt.Scroll(ui.Point{X: 200, Y: 400}, 0, 500)
			return tt
		}},
		{"theme-editor-paste-error", func(t *testing.T) *appTester {
			a, tt := themeApp(t)
			a.platform.(*fakePlatform).clipboard = "background = #12345"
			tap(t, tt, "深色模式：蔚藍漂流", "新增深色主題", "貼上主題", "套用")
			return tt
		}},
		{"theme-paste", func(t *testing.T) *appTester {
			a, tt := themeApp(t)
			a.platform.(*fakePlatform).clipboard = screen.ExportThemeText(screen.BuiltinThemes()[7])
			tap(t, tt, "深色模式：蔚藍漂流", "新增深色主題", "貼上主題")
			return tt
		}},
		{"theme-discard-dialog", func(t *testing.T) *appTester {
			tt := screenThemes(t, "深色模式：蔚藍漂流", "新增深色主題")
			retype(t, tt, "背景的色碼", "000000")
			tap(t, tt, "返回")
			return tt
		}},
		{"entry-calculator", func(t *testing.T) *appTester { _, tt := entryApp(t); return tt }},
		{"entry-expense", func(t *testing.T) *appTester { return screenEntry(t) }},
		{"entry-income", func(t *testing.T) *appTester { return screenEntry(t, "收入") }},
		{"entry-transfer", func(t *testing.T) *appTester { return screenEntry(t, "轉帳") }},
		{"entry-date-dialog", func(t *testing.T) *appTester {
			return screenEntry(t, "交易日 今日 2026/11/12 星期四，選擇日期")
		}},
		{"entry-tag-sheet", func(t *testing.T) *appTester { return screenEntry(t, "標籤") }},
		{"entry-new-tag-dialog", func(t *testing.T) *appTester { return screenEntry(t, "標籤", "新增標籤") }},
		{"entry-payment-unset", func(t *testing.T) *appTester { _, tt := reselecting(t); return tt }},
		{"entry-payment-page", func(t *testing.T) *appTester { return screenEntry(t, "付款") }},
		{"entry-merchant-page", func(t *testing.T) *appTester { return screenMerchantPage(t) }},
		{"entry-merchant-page-fills", func(t *testing.T) *appTester { return screenMerchantPage(t, "午餐", "付款", "玉山", "匯款") }},
		{"categories-expense", func(t *testing.T) *appTester { return screenCategories(t) }},
		{"categories-income", func(t *testing.T) *appTester { return screenCategories(t, "收入") }},
		{"categories-merchants", func(t *testing.T) *appTester { return screenCategories(t, "店家") }},
		{"categories-tags", func(t *testing.T) *appTester { return screenCategories(t, "標籤") }},
	}
}

func motionStrips() []motionStrip {
	return []motionStrip{
		{"tab-switch", screenApp, "統計"},
		{"month-switch", func(t *testing.T) *appTester { tt := screenHome(t); openMonths(t, tt); return tt }, "10 月"},
		{"month-panel", screenHome, "2026 年 11 月，選擇月份"},
		{"home-calendar", screenHome, "切換到月曆"},
		{"search-opens", screenHome, "搜尋"},
		{"row-into-page", screenLedgerHome, "小籠包"},
		{"ring-switch", screenLedgerHome, "月結餘 $360，點一下切換到預算"},
		{"calendar-to-list", func(t *testing.T) *appTester {
			tt := screenLedgerHome(t)
			tap(t, tt, "切換到月曆", "11 月 11 日，-180")
			return tt
		}, "切換到列表"},
		{"calendar-day", func(t *testing.T) *appTester {
			tt := screenLedgerHome(t)
			tap(t, tt, "切換到月曆", "11 月 11 日，-180")
			return tt
		}, "11 月 4 日"},
		{"entry-opens", screenApp, "記一筆"},
		{"entry-kind-switch", func(t *testing.T) *appTester { return screenEntry(t) }, "收入"},
		{"categories-push", func(t *testing.T) *appTester { return screenEntry(t) }, "類別和標籤"},
		{"recurring-push", screenTab("設定"), "定期交易"},
		{"theme-push", func(t *testing.T) *appTester { return screenThemes(t) }, "深色模式：蔚藍漂流"},
		{"sync-push", screenTab("設定"), "同步與備份"},
		{"sync-now-swap", func(t *testing.T) *appTester { return screenSync(t, pairedSetup) }, "立即同步"},
		{"sync-camera-push", func(t *testing.T) *appTester { return screenSync(t, unpairedSetup) }, "掃描 QR code 配對"},
		{"recurring-kind-switch", func(t *testing.T) *appTester {
			tt := screenRecurring(t)
			tap(t, tt, "新增定期交易")
			return tt
		}, "轉帳"},
		{"recurring-freq-switch", func(t *testing.T) *appTester {
			tt := screenRecurring(t)
			tap(t, tt, "新增定期交易")
			return tt
		}, "每週"},
		{"recurring-end-grow", func(t *testing.T) *appTester {
			tt := screenRecurring(t)
			tap(t, tt, "新增定期交易", "每年")
			tt.Scroll(ui.Point{X: 200, Y: 400}, 0, 2000)
			tt.Advance(settleTime)
			return tt
		}, "到某天"},
		{"categories-tab-switch", func(t *testing.T) *appTester { return screenCategories(t) }, "標籤"},
		{"stats-kind-switch", func(t *testing.T) *appTester { return screenStats(t, "收入", "支出") }, "收入"},
		{"stats-period-switch", func(t *testing.T) *appTester { return screenStats(t, "年", "月") }, "年"},
	}
}

func savePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func strip(frames []*image.RGBA) *image.RGBA {
	const gap = 8
	w, h := frames[0].Bounds().Dx(), frames[0].Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, len(frames)*(w+gap)-gap, h))
	draw.Draw(out, out.Bounds(), &image.Uniform{color.RGBA{128, 128, 128, 255}}, image.Point{}, draw.Src)
	for i, f := range frames {
		draw.Draw(out, image.Rect(i*(w+gap), 0, i*(w+gap)+w, h), f, f.Bounds().Min, draw.Src)
	}
	return out
}

func checkScreensDir(goos, dir string) error {
	if goos == "windows" && strings.HasPrefix(dir, "/") && !strings.HasPrefix(dir, "//") {
		return fmt.Errorf("%s=%q 在 Windows 上為 POSIX 路徑，請改用 Windows 路徑（例如 C:\\...）", screensEnv, dir)
	}
	return nil
}

func TestCheckScreensDirRejectsPOSIXPathOnWindows(t *testing.T) {
	for _, tc := range []struct {
		goos string
		dir  string
		bad  bool
	}{
		{"windows", "/c/screens", true},
		{"windows", "/tmp/screens", true},
		{"windows", `C:\screens`, false},
		{"windows", "C:/screens", false},
		{"windows", "//server/share/screens", false},
		{"linux", "/tmp/screens", false},
	} {
		err := checkScreensDir(tc.goos, tc.dir)
		if (err != nil) != tc.bad {
			t.Errorf("checkScreensDir(%q, %q) err = %v，要錯誤 = %v", tc.goos, tc.dir, err, tc.bad)
		}
	}
}

func TestScreenCheck(t *testing.T) {
	enableMotion(t)
	dir := os.Getenv(screensEnv)
	if dir == "" {
		t.Skip(screensEnv + " 沒有設定：不輸出畫面")
	}
	if err := checkScreensDir(runtime.GOOS, dir); err != nil {
		t.Fatal(err)
	}
	requireChineseFont(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range stills() {
		t.Run(s.name, func(t *testing.T) {
			tt := s.open(t)
			tt.Advance(settleTime)
			savePNG(t, filepath.Join(dir, s.name+".png"), tt.Image())
		})
	}
	for _, m := range motionStrips() {
		t.Run(m.name, func(t *testing.T) {
			tt := m.open(t)
			click(t, tt, m.act)
			var frames []*image.RGBA
			at := time.Duration(0)
			for _, f := range motionFrames {
				if f > at {
					tt.Advance(f - at - testerFrame)
					at = f
				}
				frames = append(frames, tt.Image())
			}
			savePNG(t, filepath.Join(dir, "motion-"+m.name+".png"), strip(frames))
		})
	}
}
