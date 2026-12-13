package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func recurringList(t *testing.T, a *app) []rules.RecurringRule {
	t.Helper()
	list, err := a.back.store.RecurringList(bg)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func openRecurring(t *testing.T, tt *appTester) {
	t.Helper()
	tap(t, tt, "設定", "定期交易")
	tt.Frame()
}

func saveAndSettle(t *testing.T, a *app, tt *appTester, name string) {
	t.Helper()
	tap(t, tt, name)
	jobs(a).drain()
	tt.Frame()
}

func TestANewRecurringRuleIsAddedFromSettingsAndListed(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	openRecurring(t, tt)
	wantTexts(t, tt, "還沒有定期交易")
	tap(t, tt, "新增定期交易")
	wantTexts(t, tt, "種類", "內容", "週期", "開始日", "結束", "下一次")
	tap(t, tt, "子類別 午餐")
	wantTexts(t, tt, "選擇子類別", "飲食")
	tap(t, tt, "晚餐")
	tt.Advance(settleTime)
	tap(t, tt, "金額 輸入金額", "3", "0", "0", "OK")
	tt.Advance(settleTime)
	wantTexts(t, tt, "$-300", "2026/12/12 星期六")
	saveAndSettle(t, a, tt, "新增")
	wantTexts(t, tt, "已新增「晚餐」", "進行中", "每月 12 日・下一筆 12/12")
	list := recurringList(t, a)
	if len(list) != 1 || list[0].SubcategoryID != "dinner" || list[0].Amount != 300_000 || list[0].StartDate != "2026-11-13" {
		t.Fatalf("帳本的定期交易 %+v", list)
	}
	if n := liveCount(t, a); n != 0 {
		t.Errorf("開始日在明天，帳本卻有 %d 筆交易", n)
	}
}

func TestAPastStartDateAsksBeforeRecordingThePassedScheduledDates(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	openRecurring(t, tt)
	tap(t, tt, "新增定期交易", "金額 輸入金額", "1", "2", "0", "OK")
	tt.Advance(settleTime)
	tap(t, tt, "前一天", "前一天")
	wantTexts(t, tt, "開始日在過去：儲存時補上 1 筆")
	tap(t, tt, "新增")
	wantTexts(t, tt, "將產生 1 筆交易，要儲存嗎？")
	if n := liveCount(t, a); n != 0 {
		t.Fatalf("確認之前就寫入了 %d 筆", n)
	}
	saveAndSettle(t, a, tt, "儲存")
	wantTexts(t, tt, "已記上 1 筆「午餐」")
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("確認後帳本有 %d 筆交易，要補上 11/12 的 1 筆", n)
	}
	if r := recurringList(t, a)[0]; r.LastGenerated != "2026-11-12" || r.GeneratedCount != 1 {
		t.Errorf("定期交易游標 %s／%d", r.LastGenerated, r.GeneratedCount)
	}
}

func TestAStoppedRuleMovesToStoppedAndRestartsFromTomorrow(t *testing.T) {
	a, tt := startedApp(t, func(a *app) {
		a.defaults.RecurringRules = []rules.RecurringRule{{
			ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
			Item: "房租", Amount: 1_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{20},
			StartDate: "2026-11-01", EndKind: rules.EndNever,
		}}
	})
	openRecurring(t, tt)
	tap(t, tt, "房租，每月 20 日，下一筆 11/20")
	tap(t, tt, "停止")
	wantTexts(t, tt, "停止「房租」？")
	saveAndSettle(t, a, tt, "停止")
	wantTexts(t, tt, "已停止「房租」", "已停止・每月 20 日")
	if !recurringList(t, a)[0].Stopped {
		t.Fatal("帳本的定期交易沒有停止")
	}
	tap(t, tt, "房租，已停止，每月 20 日")
	saveAndSettle(t, a, tt, "重新開始")
	wantTexts(t, tt, "已重新開始「房租」")
	if r := recurringList(t, a)[0]; r.Stopped || r.ResumedFrom != "2026-11-13" {
		t.Errorf("重新開始後 %+v", r)
	}
}

func TestRecurringPagesHaveNoUntrackedOrStaticEffects(t *testing.T) {
	a := offlineApp(t)
	s := entrySettings()
	s.RecurringRules = []rules.RecurringRule{{
		ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "房租", Amount: 1_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{20},
		StartDate: "2026-11-01", EndKind: rules.EndNever,
	}}
	useSettings(a, s)
	tt := tester(a)
	openRecurring(t, tt)
	tap(t, tt, "房租，每月 20 日，下一筆 11/20", "每週", "星期一", "每年", "後一天", "每月", "加 1", "次數", "多 1 次", "到某天")
	tap(t, tt, "轉帳", "轉入 玉山")
	click(t, tt, "返回")
	tap(t, tt, "支出", "店家 無", "麵包店", "品項 房租")
	click(t, tt, "取消")
	tap(t, tt, "金額 $-1,000", "收起計算機")
	tap(t, tt, "下一次 2026/11/20 星期五，看之後的排定日")
	wantTexts(t, tt, "排定日", "2026 年 11 月", "2027 年 1 月")
	click(t, tt, "返回")
	click(t, tt, "返回")
	tap(t, tt, "新增定期交易")
	click(t, tt, "返回")
	click(t, tt, "返回")
	assertCleanReactivity(t, tt.Tester)
}

func TestTheScheduleFollowsTheNewDay(t *testing.T) {
	a := offlineApp(t)
	s := entrySettings()
	s.RecurringRules = []rules.RecurringRule{{
		ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "房租", Amount: 1_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5},
		StartDate: "2026-11-01", EndKind: rules.EndNever, LastGenerated: "2026-11-05", GeneratedCount: 1,
	}}
	useSettings(a, s)
	tt := tester(a)
	openRecurring(t, tt)
	tap(t, tt, "房租，每月 5 日，下一筆 12/5", "下一次 2026/12/05 星期六，看之後的排定日")
	wantTexts(t, tt, "2026 年 12 月")
	a.state.Reopen("2026-12-06")
	tt.Frame()
	tt.Advance(settleTime)
	noTexts(t, tt, "2026 年 12 月")
	wantTexts(t, tt, "2027 年 1 月", "2027 年 12 月")
}

func TestATransferWithNoAccountToReceiveSaysSo(t *testing.T) {
	a := offlineApp(t)
	useSettings(a, entrySettings())
	tt := tester(a)
	openRecurring(t, tt)
	tap(t, tt, "新增定期交易", "轉帳", "轉出 現金", "現金（JPY）")
	tt.Advance(settleTime)
	tap(t, tt, "轉入 選擇帳戶")
	wantTexts(t, tt, "沒有可以轉入的帳戶")
}
