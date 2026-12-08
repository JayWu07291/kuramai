package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func usedApp(t *testing.T) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	tt := tester(a)
	click(t, tt, "記一筆")
	a.state.MerchantTagUsesCached(rules.MerchantTagUses{
		Merchants: rules.Uses{Counts: map[string]int{"seven": 3, "family": 1}},
		Tags:      rules.Uses{Counts: map[string]int{"trip": 2, "work": 1}},
	}, true)
	s := entrySettings()
	s.Merchants = append(slices.Clone(s.Merchants), rules.Merchant{ID: "seven", Name: "7-11"}, rules.Merchant{ID: "family", Name: "全家"})
	s.Tags = append(slices.Clone(s.Tags), rules.Tag{ID: "work", Name: "出差"})
	a.state.EntrySettingsRead(s, nil)
	tt.Frame()
	return a, tt
}

func TestTheEntryShowsEveryPartInsideTheWindow(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseAccount("esun")
	tt.Frame()
	parts := []string{
		"返回", "支出", "收入", "轉帳", "午餐", "新增子類別",
		"幣別 TWD", "金額", "品項", "更多品項", "付款", "店家", "標籤", "備註", "前一天", "選日期", "後一天",
	}
	for _, row := range calcRows {
		for _, k := range row {
			parts = append(parts, k.name)
		}
	}
	for _, name := range append(parts, "OK") {
		info := access(t, tt, name)
		if b := info.Bounds; info.Disabled || b.H == 0 || b.Y < 0 || b.Y+b.H > 874 {
			t.Errorf("%q 按不到：停用 %v，位置 %+v", name, info.Disabled, b)
		}
	}
}

func TestEachChipOfThePanelOpensItsSheet(t *testing.T) {
	for chip, title := range map[string]string{"付款": "付款帳戶和方式", "店家": "用過的店家", "標籤": "用過的標籤", "更多品項": "這個子類別還沒有用過的品項"} {
		t.Run(chip, func(t *testing.T) {
			a, tt := entryApp(t)
			click(t, tt, chip)
			tt.Frame()
			wantTexts(t, tt, title)
			if _, ok := tt.Find("AC"); ok {
				t.Error("Bottom Sheet 打開時，計算機還在")
			}
			click(t, tt, "關閉")
			tt.Frame()
			if a.sheet != sheetNone || !a.state.Entry.Keypad {
				t.Errorf("關閉後 sheet %v，計算機 %v", a.sheet, a.state.Entry.Keypad)
			}
		})
	}
}

func TestATapOutsideTheSheetClosesIt(t *testing.T) {
	a, tt := lunchItems(t)
	click(t, tt, "更多品項")
	tt.Frame()
	wantTexts(t, tt, "牛肉麵", "便當", "鍋貼")
	tt.ClickAt(ui.Point{X: 200, Y: 40})
	tt.Frame()
	if a.sheet != sheetNone {
		t.Errorf("點 Bottom Sheet 外面後 sheet %v", a.sheet)
	}
}

func TestAUsedMerchantChipChoosesTheMerchant(t *testing.T) {
	a, tt := usedApp(t)
	click(t, tt, "店家")
	tt.Frame()
	click(t, tt, "7-11")
	tt.Frame()
	if a.state.Entry.MerchantID != "seven" || a.sheet != sheetNone {
		t.Errorf("店家 %q，sheet %v", a.state.Entry.MerchantID, a.sheet)
	}
	wantTexts(t, tt, "7-11")
}

func TestTheMoreMerchantsSheetListsEveryMerchant(t *testing.T) {
	a, tt := usedApp(t)
	click(t, tt, "店家")
	tt.Frame()
	noTexts(t, tt, "麵包店")
	click(t, tt, "更多店家")
	tt.Frame()
	wantTexts(t, tt, "全部店家", "7-11", "全家", "麵包店")
	click(t, tt, "選 麵包店")
	tt.Frame()
	if a.state.Entry.MerchantID != "bakery" || a.sheet != sheetNone {
		t.Errorf("店家 %q，sheet %v", a.state.Entry.MerchantID, a.sheet)
	}
}

func TestUsedTagChipsChooseSeveralTags(t *testing.T) {
	a, tt := usedApp(t)
	click(t, tt, "標籤")
	tt.Frame()
	click(t, tt, "旅行")
	click(t, tt, "出差")
	click(t, tt, "關閉")
	tt.Frame()
	if got := a.state.Entry.TagIDs; !slices.Equal(got, []string{"trip", "work"}) {
		t.Errorf("標籤 %q", got)
	}
	wantTexts(t, tt, "#旅行 #出差")
}

func TestTheNoteTypedInItsSheetShowsOnItsChip(t *testing.T) {
	a, tt := entryApp(t)
	click(t, tt, "備註")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, "備註"); !ok || !tt.Focused("備註") {
		t.Fatal("備註的 Bottom Sheet 沒有輸入框，或輸入框沒有焦點")
	}
	tt.Type("和朋友")
	tt.Frame()
	click(t, tt, "關閉")
	tt.Frame()
	if a.state.Entry.Note != "和朋友" {
		t.Errorf("備註 %q", a.state.Entry.Note)
	}
	wantTexts(t, tt, "和朋友")
}

func currencyWheel(t *testing.T) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	a.state.Entry.ChooseAccount("esun")
	tt.Frame()
	click(t, tt, "幣別 TWD")
	tt.Frame()
	wantTexts(t, tt, "TWD 新台幣 $", "JPY 日圓 ¥")
	return a, tt
}

func TestTheCurrencyChosenOnTheWheelShowsInTheAmountRow(t *testing.T) {
	a, tt := currencyWheel(t)
	click(t, tt, "JPY 日圓 ¥")
	tt.Frame()
	click(t, tt, "選這個幣別")
	tt.Frame()
	if a.choosingCurrency {
		t.Error("選了幣別，視窗還開著")
	}
	access(t, tt, "幣別 JPY")
}

func TestScrollingTheWheelChoosesTheCurrencyInTheMiddle(t *testing.T) {
	a, tt := currencyWheel(t)
	r, ok := tt.Find("TWD 新台幣 $")
	if !ok {
		t.Fatal("沒有 TWD 這一列")
	}
	tt.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 2*wheelRow)
	for range 60 {
		tt.Advance(50 * time.Millisecond)
	}
	tt.Frame()
	click(t, tt, "選這個幣別")
	tt.Frame()
	if got := a.state.Entry.Amount.Currency; got != "USD" {
		t.Errorf("往下捲 2 列後選到 %s，要 USD", got)
	}
}

func TestCancellingTheWheelKeepsTheCurrency(t *testing.T) {
	a, tt := currencyWheel(t)
	click(t, tt, "JPY 日圓 ¥")
	click(t, tt, "取消")
	tt.Frame()
	if got := a.state.Entry.Amount.Currency; got != "TWD" || a.choosingCurrency {
		t.Errorf("取消後幣別 %s，視窗開著 %v", got, a.choosingCurrency)
	}
}

func TestAPressedOperatorStaysLitAndOKBecomesEquals(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "8", "+")
	if !access(t, tt, "+").Checked || access(t, tt, "−").Checked {
		t.Error("按了「+」，「+」沒有亮或別的運算鍵亮了")
	}
	noButtons(t, tt, "OK")
	tap(t, tt, "2", "=")
	if access(t, tt, "+").Checked {
		t.Error("按了「=」，「+」還亮著")
	}
	wantTexts(t, tt, "OK")
}

func TestTypingAnExistingMerchantChoosesItWithoutSending(t *testing.T) {
	a, tt := usedApp(t)
	tap(t, tt, "店家", "新的店家")
	tt.Type("全家")
	tt.Frame()
	click(t, tt, "新增店家")
	tt.Frame()
	if a.state.Entry.MerchantID != "family" || a.state.MerchantForm != nil || a.sheet != sheetNone {
		t.Errorf("店家 %q，表單 %+v，sheet %v", a.state.Entry.MerchantID, a.state.MerchantForm, a.sheet)
	}
}

func TestTheItemRowShowsOnlyTheChipsThatFitAndMoreShowsEveryItem(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseSubcategory("lunch")
	var uses []rules.ItemUse
	for i := range 20 {
		date := today
		uses = append(uses, rules.ItemUse{Item: fmt.Sprint("便當", i), Count: 20 - i, LastDate: &date})
	}
	a.state.EntryItemsRead("lunch", rules.ItemUsage{Items: uses}, nil)
	tt.Frame()
	shown := 0
	for _, info := range tt.AccessAll() {
		if !strings.HasPrefix(info.Name, "常用品項：") {
			continue
		}
		shown++
		if b := info.Bounds; b.X < 0 || b.X+b.W > 402 {
			t.Errorf("%q 超出視窗：%+v", info.Name, b)
		}
	}
	if shown == 0 || shown == 20 {
		t.Errorf("晶片列有 %d 個品項，要放得下的幾個", shown)
	}
	if !tt.HasText("便當0") || tt.HasText("便當19") {
		t.Error("晶片列沒有照使用次數放用得最多的品項")
	}
	if b := access(t, tt, "更多品項").Bounds; b.X+b.W > 402 {
		t.Errorf("「更多」超出視窗：%+v", b)
	}
	click(t, tt, "更多品項")
	tt.Frame()
	wantTexts(t, tt, "便當0", "便當19")
}
