package main

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func swipeLeft(t *testing.T, tt *appTester, name string) {
	t.Helper()
	tt.Advance(settleTime)
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("沒有 %q", name)
	}
	y := r.Y + r.H/2
	tt.Press(ui.Point{X: 360, Y: y}, 0)
	for x := float32(350); x >= 200; x -= 10 {
		tt.MoveTo(ui.Point{X: x, Y: y})
		tt.Tester.Frame()
	}
	tt.Release(ui.Point{X: 200, Y: y})
	tt.Advance(2 * time.Second)
	tt.Frame()
}

func managedLedger(t *testing.T) *appTester {
	t.Helper()
	a, tt := startedApp(t, func(*app) {})
	tap(t, tt, "記一筆", "類別和標籤")
	tt.Frame()
	return &appTester{Tester: tt.Tester, app: a}
}

func swipeAndTap(t *testing.T, tt *appTester, row, action string) {
	t.Helper()
	swipeLeft(t, tt, row)
	click(t, tt, action)
	jobs(tt.app).drain()
	tt.Frame()
}

func TestSwipingASubcategoryLeftArchivesItAndSwipingAgainUnarchivesIt(t *testing.T) {
	tt := managedLedger(t)
	if err := tt.Click("封存 晚餐"); err == nil {
		t.Error("沒有滑就按得到封存")
	}
	swipeAndTap(t, tt, "晚餐", "封存 晚餐")
	wantTexts(t, tt, "已封存")
	tap(t, tt, "顯示已封存")
	if _, ok := tt.Find("取消封存 晚餐"); !ok {
		t.Fatalf("封存後沒有取消封存：texts %q", tt.Texts())
	}
	swipeAndTap(t, tt, "晚餐", "取消封存 晚餐")
	if _, ok := tt.Find("封存 晚餐"); !ok {
		t.Errorf("取消封存後沒有封存：texts %q", tt.Texts())
	}
	noTexts(t, tt, "已封存")
}

func TestASystemSubcategorySwipesToCannotArchive(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	swipeLeft(t, tt, "匯兌損益")
	noButtons(t, tt, "封存 匯兌損益")
	before := len(jobs(a).jobs)
	click(t, tt, "不能封存 匯兌損益")
	tt.Frame()
	if n := len(jobs(a).jobs) - before; n != 0 {
		t.Errorf("按「不能封存」後送出 %d 個工作", n)
	}
}

func TestASwipeBlockedByARecurringTransactionSaysWhy(t *testing.T) {
	s := categorySettings()
	s.RecurringRules = []rules.RecurringRule{{
		ID: "lunchbox", Kind: rules.KindExpense, SubcategoryID: "dinner", AccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "便當", Amount: 100_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{1},
		StartDate: "2026-11-01", EndKind: rules.EndNever,
	}}
	_, tt := categoriesShown(t, s)
	swipeLeft(t, tt, "晚餐")
	click(t, tt, "封存 晚餐")
	tt.Frame()
	wantPrefix(t, tt, "沒有封存：定期交易「便當」還在產生中")
}
