package main

import (
	"image"
	"image/color"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func TestTheStreakLightsUpOnceTodayIsRecorded(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	if _, ok := tt.Find("連續記帳 0 天，今天還沒記帳"); !ok {
		t.Fatalf("還沒記帳時沒有連續記帳 0 天：texts %q", tt.Texts())
	}
	recordLunch(t, a, tt)
	if _, ok := tt.Find("連續記帳 1 天，今天已記帳"); !ok {
		t.Errorf("記帳後沒有連續記帳 1 天：texts %q", tt.Texts())
	}
	if p := a.platform.(*fakePlatform); len(p.haptics) == 0 || p.haptics[len(p.haptics)-1] != HapticSuccess {
		t.Errorf("連續記帳 +1 的震動 %v，要 success", p.haptics)
	}
}

func TestTappingTheRingSwitchesBetweenBalanceAndBudget(t *testing.T) {
	a, tt := homeShows(t, totals())
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(view.HomeMonthData{Month: "2026-11", Expense: 4_000_000, Income: 0, Net: -4_000_000})
	a.state.SetBudget(view.BudgetStatus{Month: "2026-11", TotalLimit: 10_000_000, TotalSpent: 4_000_000, Remaining: 6_000_000, DailyAvailable: 315_000})
	tt.Frame()
	click(t, tt, "月結餘 $-4,000，點一下切換到預算")
	tt.Frame()
	wantTexts(t, tt, "剩餘預算", "$6,000", "每日可用 $315")
	click(t, tt, "剩餘預算 $6,000，點一下切換到結餘")
	tt.Frame()
	wantTexts(t, tt, "月結餘", "$-4,000")
}

func longMonth(n int) screen.Home {
	h := totals()
	var rows []screen.HomeRow
	for range n {
		id := screen.NewID()
		rows = append(rows, screen.HomeRow{Key: id, TxID: id, Title: "小籠包", Amount: shown("$-180")})
	}
	h.Days = []screen.HomeDay{{Date: "2026-11-11", Label: "11/11 星期三", Rows: rows}}
	return h
}

func TestScrollingPastTheTotalsShowsThemInTheTopBar(t *testing.T) {
	_, tt := homeShows(t, longMonth(20))
	summary := "月支出 $-180・月收入 $48,000"
	noTexts(t, tt, summary)
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 400)
	tt.Advance(settleTime)
	wantTexts(t, tt, summary)
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, -400)
	tt.Advance(settleTime)
	noTexts(t, tt, summary)
}

func TestSwipingARowLeftDeletesItOnlyAfterConfirming(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	swipeLeft(t, tt, "午餐")
	click(t, tt, "刪除午餐")
	wantTexts(t, tt, "刪除這筆交易？")
	click(t, tt, "取消")
	jobs(a).drain()
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("取消後帳本有 %d 筆交易，要 1 筆", n)
	}
	swipeLeft(t, tt, "午餐")
	click(t, tt, "刪除午餐")
	click(t, tt, "刪除")
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("列還沒收起就刪除了，帳本有 %d 筆", n)
	}
	tt.Advance(motion("dialog-into-control").duration + settleTime)
	jobs(a).drain()
	tt.Frame()
	if n := liveCount(t, a); n != 0 {
		t.Fatalf("刪除後帳本有 %d 筆交易，要 0 筆", n)
	}
	wantTexts(t, tt, "已刪除", "這個月還沒有交易")
	if p := a.platform.(*fakePlatform); p.haptics[len(p.haptics)-1] != HapticWarning {
		t.Errorf("確認刪除的震動 %v，要 warning", p.haptics)
	}
}

func TestAMonthWithAMissingSubcategoryShowsAnErrorCardAndNoTotals(t *testing.T) {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(view.HomeMonthData{Month: "2026-11", Expense: 180_000, MissingSub: true})
	tt := tester(a)
	tt.Advance(settleTime)
	wantTexts(t, tt, "讀不到這個月的帳")
	noTexts(t, tt, "月支出", "$-180")
	if _, ok := tt.Find("重試"); !ok {
		t.Error("錯誤狀態卡沒有重試")
	}
}

func calendarMonth() view.HomeMonthData {
	lunch := rules.TransactionRow{ID: "lunch", Kind: rules.KindExpense, Date: "2026-11-11", Item: "小籠包", SubcategoryID: new("lunch"), AccountID: "cash",
		PaymentMethod: new(rules.MethodCash), OrigCurrency: "TWD", OrigAmount: 180_000, AccountDelta: -180_000, SubcatAmount: 180_000}
	m := monthOf(lunch)
	m.Expense, m.Net = 180_000, -180_000
	m.Days[0].NetAmount = -180_000
	return m
}

func TestTheCalendarShowsEachDayNetAndThePickedDay(t *testing.T) {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(calendarMonth())
	tt := tester(a)
	click(t, tt, "切換到月曆")
	tt.Advance(settleTime)
	wantTexts(t, tt, "日", "六", "-180", "11/12 星期四", "這天沒有交易")
	if _, ok := tt.Find("11 月 30 日"); !ok {
		t.Error("月曆沒有 11/30")
	}
	click(t, tt, "11 月 11 日，-180")
	tt.Frame()
	wantTexts(t, tt, "11/11 星期三", "小籠包")
	noTexts(t, tt, "這天沒有交易")
	if err := tt.Click("11 月 13 日"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	noTexts(t, tt, "11/13 星期五")
	click(t, tt, "切換到列表")
	tt.Advance(settleTime)
	noTexts(t, tt, "這天沒有交易")
}

func TestThisMonthPicksTodayAgainInTheCalendar(t *testing.T) {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(calendarMonth())
	tt := tester(a)
	click(t, tt, "切換到月曆")
	click(t, tt, "11 月 11 日，-180")
	pickMonth(t, tt, "本月")
	tt.Advance(settleTime)
	wantTexts(t, tt, "11/12 星期四")
}

func TestTheCalendarFollowsTheDateWhileTheAppStaysOpen(t *testing.T) {
	a := offlineApp(t)
	clock := noon()
	a.rates = rates.New(rates.Config{Now: func() time.Time { return clock }, URLs: []string{"http://127.0.0.1:1/{tag}/{code}"}})
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(calendarMonth())
	tt := tester(a)
	click(t, tt, "切換到月曆")
	if err := tt.Click("11 月 13 日"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	noTexts(t, tt, "11/13 星期五")
	clock = clock.Add(24 * time.Hour)
	tt.Advance(dayCheck + time.Second)
	a.state.SetHomeMonth(calendarMonth())
	tt.Frame()
	click(t, tt, "11 月 13 日")
	tt.Frame()
	wantTexts(t, tt, "11/13 星期五")
}

func TestScrollingDownShrinksTheTabsToOneAddButton(t *testing.T) {
	_, tt := homeShows(t, longMonth(30))
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 300)
	tt.Advance(settleTime)
	noButtons(t, tt, "統計", "設定")
	if _, ok := tt.Find("記一筆"); !ok {
		t.Fatal("膠囊縮小後沒有記一筆")
	}
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, -200)
	tt.Advance(settleTime)
	if _, ok := tt.Find("設定"); !ok {
		t.Error("往上捲後膠囊沒有恢復")
	}
}

func TestAnExpenseRowGrowsIntoTheEntryPage(t *testing.T) {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(calendarMonth())
	tt := tester(a)
	click(t, tt, "小籠包")
	tt.Advance(100 * time.Millisecond)
	mid, ok := tt.Find("交易種類")
	if !ok {
		t.Fatal("修改頁沒有打開")
	}
	tt.Advance(settleTime)
	rest, _ := tt.Find("交易種類")
	if mid.Y != rest.Y || mid.X != rest.X {
		t.Errorf("展開途中修改頁在 (%v, %v)，停在 (%v, %v)：要在原地展開，不是滑進來", mid.X, mid.Y, rest.X, rest.Y)
	}
}

func TestPickingTheShownMonthAgainKeepsThePickedDay(t *testing.T) {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(calendarMonth())
	tt := tester(a)
	click(t, tt, "切換到月曆")
	click(t, tt, "11 月 11 日，-180")
	pickMonth(t, tt, "11 月")
	wantTexts(t, tt, "11/11 星期三")
}

func TestTappingASwipedRowClosesItInsteadOfOpeningIt(t *testing.T) {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(calendarMonth())
	tt := tester(a)
	swipeLeft(t, tt, "小籠包")
	click(t, tt, "小籠包")
	tt.Advance(settleTime)
	if _, ok := tt.Find("交易種類"); ok {
		t.Error("滑開的列被點後打開了修改頁")
	}
	click(t, tt, "小籠包")
	tt.Advance(settleTime)
	if _, ok := tt.Find("交易種類"); !ok {
		t.Error("收回後再點，沒有打開修改頁")
	}
}

func TestAPickedMonthSlidesInWhileTheIndicatorMoves(t *testing.T) {
	_, tt := homeShows(t, totals())
	openMonths(t, tt)
	click(t, tt, "10 月")
	tt.Advance(100 * time.Millisecond)
	wantTexts(t, tt, "2026 年 10 月", "本月")
	if err := tt.Click("2026 年 10 月，選擇月份"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(settleTime)
	wantTexts(t, tt, "2026 年 10 月")
	noTexts(t, tt, "2026 年 11 月", "本月")
}

func TestTheSearchFieldGrowsOutOfTheSearchButton(t *testing.T) {
	enableMotion(t)
	_, tt := homeShows(t, totals())
	button, _ := tt.Find("搜尋")
	click(t, tt, "搜尋")
	start, _ := tt.Find("搜尋交易")
	tt.Advance(settleTime)
	rest, _ := tt.Find("搜尋交易")
	if start.W >= rest.W/2 || start.X+start.W < button.X {
		t.Errorf("搜尋框一開始在 %+v，停在 %+v：要從右上角的搜尋鈕 %+v 長出", start, rest, button)
	}
}

func typeSearch(t *testing.T, tt *appTester, text string) {
	t.Helper()
	tt.Advance(settleTime)
	if !tt.Focused("搜尋交易") {
		t.Fatal("打開搜尋後，搜尋框沒有游標")
	}
	tt.Type(text)
	tt.Frame()
	jobs(tt.app).drain()
	tt.Frame()
}

func TestSearchFindsTransactionsOfAnyMonthAndOpensTheEditPage(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	pickMonth(t, tt, "9 月")
	jobs(a).drain()
	click(t, tt, "搜尋")
	wantTexts(t, tt, "搜尋全部期間的交易")
	typeSearch(t, tt, "午")
	wantTexts(t, tt, "1 筆", "合計 $-120", "2026 年 11 月", "1 筆・$-120", "11/12 星期四")
	click(t, tt, "午餐")
	tt.Frame()
	tt.Advance(settleTime)
	if got := kindChoices(tt); !slices.Equal(got, []string{"支出", "收入"}) {
		t.Fatalf("點搜尋結果後的交易種類 %q，要修改頁的支出、收入", got)
	}
}

func TestASearchWithNoMatchOffersToClearIt(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	click(t, tt, "搜尋")
	typeSearch(t, tt, "沒有這筆")
	wantTexts(t, tt, "沒有符合「沒有這筆」的交易")
	click(t, tt, "清除搜尋")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "搜尋全部期間的交易")
	click(t, tt, "返回")
	tt.Advance(time.Second)
	noTexts(t, tt, "搜尋全部期間的交易")
	noButtons(t, tt, "搜尋交易")
}

func TestTheTopBarSummaryIsOneLineTall(t *testing.T) {
	_, tt := homeShows(t, longMonth(30))
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 400)
	tt.Advance(settleTime)
	box, ok := tt.Find("月支出 $-180・月收入 $48,000")
	if !ok {
		t.Fatal("捲過月彙總後頂欄沒有摘要")
	}
	if box.H > 20 || box.Y+box.H > topBarHeight {
		t.Errorf("頂欄摘要在 %+v，要是 1 行、在頂欄裡", box)
	}
}

func TestTheCalendarShowsOnlyTheWeeksOfItsMonth(t *testing.T) {
	if got := calendarHeight("2026-11"); got != 18+4+5*calendarRow+16 {
		t.Errorf("2026 年 11 月的月曆高 %g，要 5 週", got)
	}
	if got := calendarHeight("2026-08"); got != 18+4+6*calendarRow+16 {
		t.Errorf("2026 年 8 月的月曆高 %g，要 6 週", got)
	}
}

func TestTheMonthPanelShrinksBackIntoTheTitle(t *testing.T) {
	_, tt := homeShows(t, totals())
	openMonths(t, tt)
	tt.Advance(settleTime)
	open := tt.Image()
	if err := tt.Click("2026 年 11 月，選擇月份"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(48 * time.Millisecond)
	closing := tt.Image()
	tt.Advance(settleTime)
	closed := tt.Image()
	at := func(img image.Image) color.RGBA { return color.RGBAModel.Convert(img.At(10, 600)).(color.RGBA) }
	if at(closing) == at(open) || at(closing) == at(closed) {
		t.Errorf("關月份格的途中遮罩是 %v，要介於打開 %v 和關上 %v 之間", at(closing), at(open), at(closed))
	}
}
