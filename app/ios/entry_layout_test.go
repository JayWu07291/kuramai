package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func access(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.Access(name)
	if !ok {
		t.Fatalf("沒有 %q：texts %q", name, tt.Texts())
	}
	return info
}

func lunchItems(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, tt := entryApp(t)
	a.state.Entry.ChooseSubcategory("lunch")
	date, created, amount, currency := today, today+"T04:00:00Z", int64(160), "TWD"
	a.state.EntryItemsRead("lunch", rules.ItemUsage{Items: []rules.ItemUse{
		{Item: "牛肉麵", Count: 3, LastDate: &date, LastCreatedAt: &created, LastAmount: &amount, LastCurrency: &currency},
		{Item: "便當", Count: 1, LastDate: &date},
		{Item: "鍋貼", Count: 1, Hidden: true},
	}}, nil)
	tt.Frame()
	return a, tt
}

func TestTheFrequentItemsFillTheItemAndTheFirstClearsIt(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "收起", "常用品項：牛肉麵")
	tt.Frame()
	if e := a.state.Entry; e.Item != "牛肉麵" || e.Amount.Expr != "160" {
		t.Errorf("品項 %q 金額 %q，要 牛肉麵 160", e.Item, e.Amount.Expr)
	}
	tap(t, tt, "不填品項（午餐）")
	tt.Frame()
	if e := a.state.Entry; e.Item != "" || e.Amount.Expr != "" {
		t.Errorf("清除後品項 %q 金額 %q", e.Item, e.Amount.Expr)
	}
}

func TestTypingTheItemDropsTheLastAmount(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "收起", "常用品項：牛肉麵", "品項")
	tt.Type("湯")
	tt.Frame()
	if e := a.state.Entry; !strings.Contains(e.Item, "湯") || e.Amount.Expr != "" {
		t.Errorf("品項 %q 金額 %q，要有「湯」和空的金額", e.Item, e.Amount.Expr)
	}
}

func TestTheMoreListChoosesAnItemAndHidesItOnline(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "收起", "更多品項")
	tt.Frame()
	wantTexts(t, tt, "更多品項", "鍋貼")
	if access(t, tt, "隱藏 便當").Disabled || access(t, tt, "取消隱藏 鍋貼").Disabled {
		t.Error("連線時，隱藏的按鈕停用")
	}
	click(t, tt, "隱藏 便當")
	click(t, tt, "選 鍋貼")
	tt.Frame()
	if a.state.Entry.Item != "鍋貼" || a.showingMore {
		t.Errorf("品項 %q，清單還開著 %v", a.state.Entry.Item, a.showingMore)
	}
}

func TestOfflineTheHideButtonsAndTheAddButtonsAreDisabled(t *testing.T) {
	a, tt := lunchItems(t)
	a.state.CameOnline(false)
	tt.Frame()
	for _, name := range []string{"新增子類別", "新增標籤"} {
		if !access(t, tt, name).Disabled {
			t.Errorf("離線時 %q 可以按", name)
		}
	}
	tap(t, tt, "收起", "新增標籤")
	tt.Frame()
	if a.state.TagForm != nil {
		t.Error("離線時按得到「新增標籤」")
	}
	tap(t, tt, "更多品項")
	tt.Frame()
	if !access(t, tt, "隱藏 便當").Disabled {
		t.Error("離線時「隱藏 便當」可以按")
	}
	wantTexts(t, tt, "隱藏品項需要連線")
}

func TestTheAddButtonsOpenTheirForms(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "收起", "新增子類別")
	tt.Frame()
	if f := a.state.SubcategoryForm; f == nil || f.CategoryID != "food" {
		t.Fatalf("新增子類別的表單 %+v", f)
	}
	wantTexts(t, tt, "新增子類別")
	click(t, tt, "不新增")
	tt.Frame()
	if a.state.SubcategoryForm != nil {
		t.Error("「不新增」沒有關掉表單")
	}
	tap(t, tt, "新增標籤")
	tt.Frame()
	if a.state.TagForm == nil {
		t.Fatal("沒有新增標籤的表單")
	}
	tt.Type("出差")
	click(t, tt, "新增")
	tt.Frame()
	if f := a.state.TagForm; f == nil || f.Name != "出差" || f.Change.State != screen.ChangeSending {
		t.Errorf("新增標籤後的表單 %+v", f)
	}
}

func TestTheSubcategoriesShowInTheOrderTheEntryGives(t *testing.T) {
	a := newApp(t, fakeworker.New(t).URL, t.TempDir(), t.TempDir())
	if _, err := a.sync.ReadSubcategoryUses(t.Context()); err != nil {
		t.Fatal(err)
	}
	tt := tester(a)
	click(t, tt, "記一筆")
	s := entrySettings()
	s.Subcategories[0], s.Subcategories[1] = s.Subcategories[1], s.Subcategories[0]
	a.state.EntrySettingsRead(s, nil)
	tt.Frame()
	lunch, dinner := access(t, tt, "午餐"), access(t, tt, "晚餐")
	if lunch.Bounds.X >= dinner.Bounds.X || !lunch.Checked {
		t.Errorf("午餐 %+v，晚餐 %+v：用過 3 次的午餐要在前面且選好", lunch, dinner.Bounds)
	}
}

func TestAForeignEPayFromABankAccountHasTwoAmountBoxes(t *testing.T) {
	a, tt := entryApp(t)
	e := a.state.Entry
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	tt.Frame()
	if got, _ := tt.AccessByRole(ui.RolePopUpButton, "幣別"); got.Value != "TWD 新台幣" {
		t.Errorf("幣別 %+v", got)
	}
	e.ChooseCurrency("JPY")
	tt.Frame()
	if !access(t, tt, ".").Disabled {
		t.Error("JPY 的小數點可以按")
	}
	tap(t, tt, "1", "0", "0", "0", "實際台幣金額", "2", "3", "0")
	if e.Amount.Expr != "1000" || e.Second.Expr != "230" {
		t.Errorf("金額 %q，實際台幣金額 %q", e.Amount.Expr, e.Second.Expr)
	}
}

func TestOfflineAForeignPaymentIsCalculatedLater(t *testing.T) {
	a, tt := entryApp(t)
	a.state.CameOnline(false)
	a.state.Entry.ChooseAccount("cash-jpy")
	tap(t, tt, "1", "0", "0", "0")
	wantTexts(t, tt, "上線後計算")
}

func TestAnExchangeShowsItsRate(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "收起", "轉帳")
	e := a.state.Entry
	e.ChooseAccount("esun")
	e.ChooseToAccount("cash-jpy")
	tt.Frame()
	tap(t, tt, "金額", "2", "3", "0", "換到的金額", "1", "0", "0", "0")
	wantTexts(t, tt, "1 JPY = 0.23 TWD")
}

func TestManySubcategoriesLeaveTheKindsAndSaveInReach(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	click(t, tt, "記一筆")
	s := entrySettings()
	for i := range 40 {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: fmt.Sprint("s", i), CategoryID: "food", Kind: rules.KindExpense, Name: fmt.Sprint("點心", i)})
	}
	a.state.EntrySettingsRead(s, nil)
	tt.Frame()
	click(t, tt, "儲存")
	click(t, tt, "收入")
	if a.state.Entry.Kind != rules.KindIncome {
		t.Errorf("點「收入」後是 %s", a.state.Entry.Kind)
	}
}

func TestAShortcutURLOpensTheEntry(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	a.openURL("kuramai-test://new?amount=120&item=" + "%E6%8B%89%E9%BA%B5")
	a.state.EntrySettingsRead(entrySettings(), nil)
	tt.Frame()
	wantTexts(t, tt, "記一筆", "120")
	if got, _ := tt.AccessByRole(ui.RoleTextField, "品項"); got.Value != "拉麵" {
		t.Errorf("品項 %+v", got)
	}
}

func TestTheLoginCallbackStillGoesToTheLoginPackage(t *testing.T) {
	a := offlineApp(t)
	a.state = screen.New(false, true, today, screen.Preferences{})
	a.auth = auth.New(auth.Config{Secrets: memSecrets{}})
	a.openURL("kuramai-test://oauth/callback?code=x&state=y")
	if !a.state.AuthBusy || a.state.Entry != nil {
		t.Errorf("登入中 %v，記帳頁 %v", a.state.AuthBusy, a.state.Entry != nil)
	}
}

func TestAYenPaymentShowsItsFxCostBeforeSaving(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseAccount("cash-jpy")
	tap(t, tt, "1", "0", "0", "0")
	wantTexts(t, tt, "≈ NT$…・換匯成本")
}
