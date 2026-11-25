package main

import (
	"fmt"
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
	date, created, amount, currency := today, today+"T04:00:00Z", int64(160_000), "TWD"
	a.state.EntryItemsRead("lunch", rules.ItemUsage{Items: []rules.ItemUse{
		{Item: "牛肉麵", Count: 3, LastDate: &date, LastCreatedAt: &created, LastAmount: &amount, LastCurrency: &currency},
		{Item: "便當", Count: 1, LastDate: &date},
		{Item: "鍋貼", Count: 1, Hidden: true},
	}}, nil)
	tt.Frame()
	tap(t, tt, "收起")
	return a, tt
}

func TestAFrequentItemChipChoosesTheItem(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "常用品項：牛肉麵")
	if got := a.state.Entry.Item; got != "牛肉麵" {
		t.Errorf("品項 %q", got)
	}
}

func TestTheSubcategoryChipClearsTheItem(t *testing.T) {
	a, tt := lunchItems(t)
	a.state.Entry.ChooseItem("便當")
	tt.Frame()
	tap(t, tt, "不填品項（午餐）")
	if got := a.state.Entry.Item; got != "" {
		t.Errorf("品項 %q", got)
	}
}

func TestTypingTheItemGoesThroughTypeItem(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "常用品項：牛肉麵", "品項")
	tt.Type("湯")
	tt.Frame()
	if e := a.state.Entry; e.Amount.Display() != "0" {
		t.Errorf("打字後還有帶入的金額 %q：品項框沒有呼叫 TypeItem", e.Amount.Display())
	}
}

func TestTheMoreListShowsEveryItem(t *testing.T) {
	_, tt := lunchItems(t)
	tap(t, tt, "更多品項")
	tt.Frame()
	wantTexts(t, tt, "更多品項", "牛肉麵", "便當", "鍋貼")
}

func TestAnItemInTheMoreListCanBeChosen(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "更多品項")
	tt.Frame()
	click(t, tt, "選 鍋貼")
	tt.Frame()
	if a.state.Entry.Item != "鍋貼" || a.showingMore {
		t.Errorf("品項 %q，清單還開著 %v", a.state.Entry.Item, a.showingMore)
	}
}

func TestOnlineTheHideButtonsCanBeTapped(t *testing.T) {
	_, tt := lunchItems(t)
	tap(t, tt, "更多品項")
	tt.Frame()
	for _, name := range []string{"隱藏 便當", "取消隱藏 鍋貼"} {
		if access(t, tt, name).Disabled {
			t.Errorf("連線時 %q 停用", name)
		}
	}
}

func TestOfflineTheHideButtonsAreDisabled(t *testing.T) {
	a, tt := lunchItems(t)
	a.state.CameOnline(false)
	tap(t, tt, "更多品項")
	tt.Frame()
	if !access(t, tt, "隱藏 便當").Disabled {
		t.Error("離線時「隱藏 便當」可以按")
	}
}

func TestOfflineTheAddButtonsAreDisabled(t *testing.T) {
	a, tt := entryApp(t)
	a.state.CameOnline(false)
	tt.Frame()
	for _, name := range []string{"新增子類別", "新增標籤"} {
		if !access(t, tt, name).Disabled {
			t.Errorf("離線時 %q 可以按", name)
		}
	}
}

func TestTheAddSubcategoryButtonOpensItsForm(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "收起", "新增子類別")
	tt.Frame()
	if a.state.SubcategoryForm == nil {
		t.Fatal("沒有新增子類別的表單")
	}
	wantTexts(t, tt, "名稱", "不新增")
}

func TestTheAddTagFormSendsTheTypedName(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "收起", "新增標籤")
	tt.Frame()
	tt.Type("出差")
	click(t, tt, "新增")
	tt.Frame()
	if f := a.state.TagForm; f == nil || f.Name != "出差" || f.Change.State != screen.ChangeSending {
		t.Errorf("新增標籤後的表單 %+v", f)
	}
}

func TestNotAddingClosesTheForm(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "收起", "新增標籤")
	tt.Frame()
	click(t, tt, "不新增")
	tt.Frame()
	if a.state.TagForm != nil {
		t.Error("「不新增」沒有關掉表單")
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
	if first := a.state.Entry.Subcategories()[0].Name; first != "午餐" {
		t.Fatalf("打開記帳頁時沒有用快取的使用次數：第 1 個子類別 %q", first)
	}
	if lunch, dinner := access(t, tt, "午餐"), access(t, tt, "晚餐"); lunch.Bounds.X >= dinner.Bounds.X {
		t.Errorf("午餐 %+v 沒有畫在晚餐 %+v 前面", lunch.Bounds, dinner.Bounds)
	}
}

func TestTheCurrencyMenuShowsTheChosenCurrency(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseAccount("esun")
	a.state.Entry.ChooseCurrency("JPY")
	tt.Frame()
	if got, _ := tt.AccessByRole(ui.RolePopUpButton, "幣別"); got.Value != "JPY 日圓" {
		t.Errorf("幣別 %+v", got)
	}
}

func TestTheKeypadDotCanBeTappedForEveryCurrency(t *testing.T) {
	a, tt := entryApp(t)
	if access(t, tt, ".").Disabled {
		t.Error("TWD 的「.」停用")
	}
	a.state.Entry.ChooseAccount("cash-jpy")
	tt.Frame()
	if access(t, tt, ".").Disabled {
		t.Error("JPY 的「.」停用")
	}
}

func TestTheSecondAmountBoxTakesTheKeypad(t *testing.T) {
	a, tt := entryApp(t)
	e := a.state.Entry
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	e.ChooseCurrency("JPY")
	tt.Frame()
	tap(t, tt, "1", "實際台幣金額", "2")
	if e.Amount.Display() != "1" || e.Second.Display() != "2" {
		t.Errorf("金額 %q，實際台幣金額 %q", e.Amount.Display(), e.Second.Display())
	}
}

func TestTheConversionNoteIsShownBeforeSaving(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseAccount("cash-jpy")
	tap(t, tt, "1", "0", "0", "0")
	wantPrefix(t, tt, "≈ NT$")
}

func TestAnExchangeShowsItsRate(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "收起", "轉帳")
	e := a.state.Entry
	e.ChooseAccount("esun")
	e.ChooseToAccount("cash-jpy")
	tt.Frame()
	tap(t, tt, "金額", "2", "3", "0", "換到的金額", "1", "0", "0", "0")
	wantPrefix(t, tt, "1 JPY = ")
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
	a.state.Entry.Press("8")
	a.state.Entry.Press(screen.KeyPlus)
	tt.Frame()
	click(t, tt, "儲存")
	if a.state.Entry.Amount.Display() != "16" {
		t.Error("「儲存」沒有呼叫 EntrySave")
	}
	click(t, tt, "收入")
	if a.state.Entry.Kind != rules.KindIncome {
		t.Errorf("點「收入」後是 %s", a.state.Entry.Kind)
	}
}

func TestAShortcutURLOpensTheEntry(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	a.openURL("kuramai-test://new?amount=120&item=%E6%8B%89%E9%BA%B5")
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
