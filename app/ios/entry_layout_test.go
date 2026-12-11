package main

import (
	"fmt"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func access(t *testing.T, tt *appTester, name string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("沒有 %q：texts %q", name, tt.Texts())
	}
	return info
}

func lunchItems(t *testing.T) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	a.state.Entry.ChooseSubcategory("lunch")
	date, created, amount, currency := today, today+"T04:00:00Z", int64(160_000), "TWD"
	a.state.SetItemUsage("lunch", rules.ItemUsage{Items: []rules.ItemUse{
		{Item: "牛肉麵", Count: 3, LastDate: &date, LastCreatedAt: &created, LastAmount: &amount, LastCurrency: &currency},
		{Item: "便當", Count: 1, LastDate: &date},
		{Item: "鍋貼", Count: 1, LastDate: &date},
	}})
	tt.Frame()
	return a, tt
}

func TestAFrequentItemChipChoosesTheItem(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "常用品項：牛肉麵")
	if got := a.state.Entry.Item; got != "牛肉麵" {
		t.Errorf("品項 %q", got)
	}
}

func TestTappingTheChosenItemChipClearsTheItem(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "常用品項：牛肉麵")
	tap(t, tt, "常用品項：牛肉麵")
	if got := a.state.Entry.Item; got != "" {
		t.Errorf("品項 %q，再按一次選了的晶片要清除", got)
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
	wantTexts(t, tt, "午餐的品項", "牛肉麵", "便當", "鍋貼", "上次 $160・現金")
}

func TestAnItemInTheMoreListCanBeChosen(t *testing.T) {
	a, tt := lunchItems(t)
	tap(t, tt, "更多品項")
	tt.Frame()
	click(t, tt, "選 鍋貼")
	tt.Frame()
	if sh := a.sheetSig.Peek(); sh != sheetNone {
		t.Errorf("選了品項後清單還開著 %v", sh)
	}
	if !access(t, tt, "常用品項：鍋貼").Checked {
		t.Error("選了鍋貼，常用品項的鍋貼沒有選起來")
	}
}

func TestTheAddSubcategoryButtonOpensItsForm(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "新增子類別")
	tt.Frame()
	if a.state.SubcategoryForm == nil {
		t.Fatal("沒有新增子類別的表單")
	}
	wantTexts(t, tt, "新增子類別", "名稱", "主類別", "顏色", "圖示")
}

func TestATagTypedInTheTagSheetIsSent(t *testing.T) {
	a, tt := entryApp(t)
	hidePad(t, tt)
	tap(t, tt, "標籤", "新增標籤")
	tt.Type("出差")
	tt.Frame()
	click(t, tt, "新增")
	tt.Frame()
	if f := a.state.TagForm; f == nil || f.Name != "出差" || f.Change.State != screen.ChangeSending {
		t.Errorf("新增標籤後的表單 %+v", f)
	}
}

func TestNotAddingClosesTheSubcategoryForm(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "新增子類別")
	tt.Frame()
	click(t, tt, "返回")
	tt.Frame()
	if a.state.SubcategoryForm != nil {
		t.Error("「不新增」沒有關掉表單")
	}
}

func TestTheSubcategoriesShowInTheOrderTheEntryGives(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	click(t, tt, "記一筆")
	s := entrySettings()
	s.Subcategories[0], s.Subcategories[1] = s.Subcategories[1], s.Subcategories[0]
	a.state.SetSettings(s, rules.Uses{Counts: map[string]int{"lunch": 5, "dinner": 1}}, rules.MerchantTagUses{})
	tt.Frame()
	if first := a.state.Entry.Subcategories()[0].Name; first != "午餐" {
		t.Fatalf("打開記帳頁時沒有用快取的使用次數：第 1 個子類別 %q", first)
	}
	if lunch, dinner := access(t, tt, "午餐"), access(t, tt, "晚餐"); lunch.Bounds.X >= dinner.Bounds.X {
		t.Errorf("午餐 %+v 沒有畫在晚餐 %+v 前面", lunch.Bounds, dinner.Bounds)
	}
}

func TestTheCurrencyButtonShowsTheChosenCurrency(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseAccount("esun")
	a.state.Entry.ChooseCurrency("JPY")
	tt.Frame()
	access(t, tt, "幣別 JPY")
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
	tap(t, tt, "1", "實際扣款 NT$", "2")
	if e.Amount.Display() != "1" || e.Second.Display() != "2" {
		t.Errorf("金額 %q，實際扣款 %q", e.Amount.Display(), e.Second.Display())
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
	tap(t, tt, "轉帳")
	e := a.state.Entry
	e.ChooseAccount("esun")
	e.ChooseToAccount("cash-jpy")
	tt.Frame()
	tap(t, tt, "金額", "2", "3", "0", "換到的金額", "1", "0", "0", "0")
	wantPrefix(t, tt, "1 JPY = ")
}

func TestManySubcategoriesLeaveTheKindsThePanelAndTheKeypadInReach(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	click(t, tt, "記一筆")
	s := entrySettings()
	for i := range 40 {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: fmt.Sprint("s", i), CategoryID: "food", Kind: rules.KindExpense, Name: fmt.Sprint("點心", i)})
	}
	useSettings(a, s)
	a.state.Entry.Press("8")
	a.state.Entry.Press(screen.KeyPlus)
	tt.Frame()
	tt.Scroll(ui.Point{X: 200, Y: 200}, 0, 2000)
	tt.Frame()
	click(t, tt, "=")
	if a.state.Entry.Amount.Display() != "16" {
		t.Error("「=」沒有按到計算機")
	}
	click(t, tt, "7")
	if a.state.Entry.Amount.Display() != "7" {
		t.Errorf("按「7」後金額 %q", a.state.Entry.Amount.Display())
	}
	hidePad(t, tt)
	click(t, tt, "標籤")
	tt.Frame()
	if a.sheetSig.Peek() != sheetTags {
		t.Error("「標籤」沒有打開 Bottom Sheet")
	}
	click(t, tt, "關閉")
	tt.Frame()
	click(t, tt, "收入")
	if a.state.Entry.Kind != rules.KindIncome {
		t.Errorf("點「收入」後是 %s", a.state.Entry.Kind)
	}
}

func TestAShortcutURLOpensTheEntry(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	a.openURL("kuramai-test://new?amount=120&item=%E6%8B%89%E9%BA%B5")
	useSettings(a, entrySettings())
	tt.Frame()
	wantTexts(t, tt, "$120", "拉麵")
}

func TestANewTagClosesItsDialogWithoutCallingItTaken(t *testing.T) {
	_, tt := entryApp(t)
	hidePad(t, tt)
	tap(t, tt, "標籤", "新增標籤")
	tt.Type("出差")
	tt.Frame()
	click(t, tt, "新增")
	tt.Frame()
	noTexts(t, tt, "已有這個標籤", "例如：旅行-大阪")
}

func TestPressingDoneFinishesTypingBeforeTheKeyboardMovesAnything(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "品項")
	tt.Advance(settleTime)
	r, ok := tt.Find("完成")
	if !ok {
		t.Fatal("沒有「完成」")
	}
	tt.Press(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0)
	tt.Frame()
	if sh := a.sheetSig.Peek(); sh != sheetNone {
		t.Errorf("按下「完成」後 sheet %v，要馬上收起", sh)
	}
}

func TestTheFormPanelTakesTheTapsOverTheGridBehindIt(t *testing.T) {
	a, tt := entryApp(t)
	s := entrySettings()
	for i := range 40 {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: fmt.Sprint("s", i), CategoryID: "food", Kind: rules.KindExpense, Name: fmt.Sprint("點心", i)})
	}
	useSettings(a, s)
	tt.Frame()
	tt.Advance(settleTime)
	before := access(t, tt, "午餐").Checked
	amount := access(t, tt, "金額").Bounds
	tt.ClickAt(ui.Point{X: 340, Y: amount.Y - 6})
	tt.Frame()
	if access(t, tt, "午餐").Checked != before {
		t.Error("點表單面板的空白處，選到了後面的子類別")
	}
}
