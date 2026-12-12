package main

import (
	"errors"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func TestAccountsAreListedInGroupsWithoutATotal(t *testing.T) {
	a, tt := accountsShown(t)
	wantTexts(t, tt, "現金和銀行", "外幣", "電子票證", "Suica", "投資", "現金", "$-500", "玉山", "現金（JPY）", "¥50,000", "元大證券", "成本", "交割帳戶 玉山")
	noTexts(t, tt, "總資產")
	a.state.SetTodayRate("JPY", 0.2)
	tt.Frame()
	wantTexts(t, tt, "約 NT$10,000")
}

func TestAFailedAccountsReadOffersARetry(t *testing.T) {
	a, tt := accountsShown(t)
	a.state.AccountsFailed(errors.New("disk I/O error"))
	a.bump()
	tt.Frame()
	wantTexts(t, tt, "讀不到帳戶", "重試")
	noTexts(t, tt, "玉山")
	noButtons(t, tt, "新增付款帳戶")
}

func TestAccountsShowASkeletonWhileLoading(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	tt := tester(a)
	wantTexts(t, tt, "載入中")
	noButtons(t, tt, "新增付款帳戶")
	a.state.SetAccounts(view.AccountsData{})
	a.bump()
	tt.Advance(settleTime)
	noTexts(t, tt, "載入中")
	if _, ok := tt.Find("新增付款帳戶"); !ok {
		t.Error("讀到帳戶後沒有新增按鈕")
	}
}

func TestScrollingTheAccountsShrinksTheTabsToOneAddButton(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	var many []view.AccountSummary
	for range 40 {
		many = append(many, view.AccountSummary{Account: rules.PaymentAccount{ID: screen.NewID(), Name: "帳戶", Currency: "TWD"}})
	}
	a.state.SetAccounts(view.AccountsData{CashAndBank: many})
	tt := tester(a)
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 300)
	tt.Advance(settleTime)
	noButtons(t, tt, "統計", "設定")
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, -200)
	tt.Advance(settleTime)
	if _, ok := tt.Find("設定"); !ok {
		t.Error("往上捲後膠囊沒有恢復")
	}
}

func TestAccountNamesLeaveWithTheirRowsOnATabSwitch(t *testing.T) {
	_, tt := accountsShown(t)
	tt.Advance(settleTime)
	row, _ := tt.Find("玉山，$0")
	name, _ := tt.Find("玉山")
	click(t, tt, "設定")
	tt.Advance(150 * time.Millisecond)
	rowNow, ok := tt.Find("玉山，$0")
	nameNow, ok2 := tt.Find("玉山")
	if !ok || !ok2 {
		t.Fatal("換頁一半時帳戶列已經不見")
	}
	if rowMoved, nameMoved := rowNow.X-row.X, nameNow.X-name.X; rowMoved == 0 || abs32(rowMoved-nameMoved) > 1 {
		t.Errorf("換頁時列移了 %v，名稱移了 %v，要一起移", rowMoved, nameMoved)
	}
}

func TestFloatingActionsSitAtTheTabCapsuleHeight(t *testing.T) {
	_, tt := accountsShown(t)
	tt.SetInsets(59, 0, 34, 0)
	tt.Advance(settleTime)
	tabs, _ := tt.Find("分頁")
	tap(t, tt, "玉山")
	tt.Advance(settleTime)
	count, ok := tt.Find("盤點")
	if !ok {
		t.Fatal("帳戶頁沒有盤點")
	}
	if got, want := count.Y+count.H, tabs.Y+tabs.H; abs32(got-want) > 1 {
		t.Errorf("盤點的底在 %v，分頁膠囊的底在 %v，要一樣高", got, want)
	}
}

func TestAnAccountPagePushesInFromTheRight(t *testing.T) {
	_, tt := accountsShown(t)
	click(t, tt, "玉山，$0")
	tt.Advance(100 * time.Millisecond)
	mid, ok := tt.Find("帳戶設定")
	if !ok {
		t.Fatal("帳戶頁沒有打開")
	}
	tt.Advance(settleTime)
	end, _ := tt.Find("帳戶設定")
	if mid.X-end.X < 40 || mid.Y != end.Y {
		t.Errorf("帳戶頁打開途中在 %v，停在 %v，要從右邊水平推進來", mid, end)
	}
}

func TestArchivedAccountsOpenOnTheirOwnPage(t *testing.T) {
	_, tt := accountsShown(t)
	noTexts(t, tt, "舊帳戶")
	tap(t, tt, "已封存，1")
	wantTexts(t, tt, "舊帳戶")
}

func TestSettingsTabShowsVersionAndBuild(t *testing.T) {
	a := offlineApp(t)
	a.about = about{version: "0.1.0", build: "12", channel: "test"}
	tt := tester(a)
	click(t, tt, "設定")
	wantTexts(t, tt, "版本 0.1.0（build 12）", "test")
}

func TestManyAccountsLeaveTheTabsInReach(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	var many []view.AccountSummary
	for range 40 {
		many = append(many, view.AccountSummary{Account: rules.PaymentAccount{ID: screen.NewID(), Name: "帳戶", Currency: "TWD"}})
	}
	a.state.SetAccounts(view.AccountsData{CashAndBank: many})
	click(t, tester(a), "設定")
}

func TestAPageReturnsWhenDraggedFromTheLeftEdge(t *testing.T) {
	_, tt := accountsShown(t)
	tap(t, tt, "已封存，1")
	tt.Advance(settleTime)
	before, _ := tt.Find("舊帳戶")
	tt.FingerDown(ui.Point{X: 5, Y: 400})
	tt.FingerMove(ui.Point{X: 55, Y: 400})
	tt.FingerMove(ui.Point{X: 105, Y: 400})
	tt.Frame()
	moved, _ := tt.Find("舊帳戶")
	if shift := moved.X - before.X; shift < 80 || shift > 120 {
		t.Errorf("手指移了 100，頁面移了 %v", shift)
	}
	tt.FingerMove(ui.Point{X: 300, Y: 400})
	tt.FingerUp(ui.Point{X: 300, Y: 400})
	tt.Advance(settleTime)
	noTexts(t, tt, "舊帳戶")
}

func TestAShortEdgeDragKeepsThePage(t *testing.T) {
	_, tt := accountsShown(t)
	tap(t, tt, "已封存，1")
	tt.Advance(settleTime)
	before, _ := tt.Find("舊帳戶")
	tt.FingerDown(ui.Point{X: 5, Y: 400})
	tt.Advance(100 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 40, Y: 400})
	tt.Advance(100 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 60, Y: 400})
	tt.Advance(200 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 60, Y: 400})
	tt.Advance(2 * settleTime)
	after, ok := tt.Find("舊帳戶")
	if !ok || after.X != before.X {
		t.Errorf("短短拖一下以後，頁面在 %v（%v），要回到 %v", after.X, ok, before.X)
	}
}
