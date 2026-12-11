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
	s := entrySettings()
	s.Merchants = append(slices.Clone(s.Merchants), rules.Merchant{ID: "seven", Name: "7-11"}, rules.Merchant{ID: "family", Name: "全家"})
	s.Tags = append(slices.Clone(s.Tags), rules.Tag{ID: "work", Name: "出差"})
	a.state.SetSettings(s, rules.Uses{}, rules.MerchantTagUses{
		Merchants: rules.Uses{Counts: map[string]int{"seven": 3, "family": 1}},
		Tags:      rules.Uses{Counts: map[string]int{"trip": 2, "work": 1}},
	})
	tt.Frame()
	return a, tt
}

func TestTheEntryShowsEveryPartInsideTheWindow(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseAccount("esun")
	tt.Frame()
	parts := []string{
		"關閉", "支出", "收入", "轉帳", "類別和標籤", "午餐", "新增子類別",
		"幣別 TWD", "金額", "品項", "付款", "店家", "標籤", "備註", "前一天", "後一天", "儲存",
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

func TestEachRowOfThePanelOpensItsPage(t *testing.T) {
	for row, want := range map[string][2]string{"付款": {"帳戶", "返回"}, "店家": {"搜尋或新增店家", "返回"}, "標籤": {"新增標籤", "關閉"}} {
		t.Run(row, func(t *testing.T) {
			a, tt := entryApp(t)
			hidePad(t, tt)
			click(t, tt, row)
			tt.Frame()
			wantTexts(t, tt, want[0])
			click(t, tt, want[1])
			tt.Frame()
			if a.sheetSig.Peek() != sheetNone {
				t.Errorf("關閉後 sheet %v", a.sheetSig.Peek())
			}
			wantTexts(t, tt, "付款", "店家", "標籤", "備註")
		})
	}
}

func TestATapOutsideTheSheetClosesIt(t *testing.T) {
	a, tt := entryApp(t)
	hidePad(t, tt)
	click(t, tt, "標籤")
	tt.Frame()
	wantTexts(t, tt, "旅行", "新增標籤")
	tt.ClickAt(ui.Point{X: 200, Y: 40})
	tt.Frame()
	if a.sheetSig.Peek() != sheetNone {
		t.Errorf("點 Bottom Sheet 外面後 sheet %v", a.sheetSig.Peek())
	}
}

func TestAUsedMerchantChipChoosesTheMerchant(t *testing.T) {
	a, tt := usedApp(t)
	hidePad(t, tt)
	click(t, tt, "店家")
	tt.Frame()
	click(t, tt, "選 7-11")
	tt.Frame()
	if sh := a.sheetSig.Peek(); sh != sheetNone {
		t.Errorf("選了店家後 sheet %v", sh)
	}
	wantMerchant(t, tt, "7-11")
}

func TestTheMerchantPageListsEveryMerchantMostUsedFirst(t *testing.T) {
	a, tt := usedApp(t)
	hidePad(t, tt)
	click(t, tt, "店家")
	tt.Frame()
	seven, family, bakery := access(t, tt, "選 7-11").Bounds, access(t, tt, "選 全家").Bounds, access(t, tt, "選 麵包店").Bounds
	if seven.Y >= family.Y || family.Y >= bakery.Y {
		t.Errorf("店家的順序 7-11 %v、全家 %v、麵包店 %v，要照用過的次數", seven.Y, family.Y, bakery.Y)
	}
	click(t, tt, "選 麵包店")
	tt.Frame()
	if sh := a.sheetSig.Peek(); sh != sheetNone {
		t.Errorf("選了店家後 sheet %v", sh)
	}
	wantMerchant(t, tt, "麵包店")
}

func TestUsedTagChipsChooseSeveralTags(t *testing.T) {
	a, tt := usedApp(t)
	hidePad(t, tt)
	click(t, tt, "標籤")
	tt.Frame()
	click(t, tt, "旅行")
	click(t, tt, "出差")
	click(t, tt, "關閉")
	tt.Frame()
	if got := a.state.Entry.TagIDs; !slices.Equal(got, []string{"trip", "work"}) {
		t.Errorf("標籤 %q", got)
	}
	wantTexts(t, tt, "旅行、出差")
}

func TestTheNoteTypedInItsSheetShowsOnItsChip(t *testing.T) {
	a, tt := entryApp(t)
	hidePad(t, tt)
	click(t, tt, "備註")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, "備註"); !ok {
		t.Fatal("備註沒有輸入框")
	}
	tt.Type("和朋友")
	tt.Frame()
	click(t, tt, "完成")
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
	if a.currencyOpen.Peek() {
		t.Error("選了幣別，視窗還開著")
	}
	access(t, tt, "幣別 JPY")
}

func TestDraggingTheWheelChoosesTheCurrencyInTheMiddle(t *testing.T) {
	a, tt := currencyWheel(t)
	tt.Advance(settleTime)
	r, ok := tt.Find("TWD 新台幣 $")
	if !ok {
		t.Fatal("沒有 TWD 這一列")
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	for dy := float32(4); dy <= 2*wheelRow; dy += 4 {
		tt.MoveTo(ui.Point{X: at.X, Y: at.Y - dy})
		tt.Tester.Frame()
	}
	tt.Advance(100 * time.Millisecond)
	tt.Release(ui.Point{X: at.X, Y: at.Y - 2*wheelRow})
	tt.Advance(2 * time.Second)
	tt.Frame()
	click(t, tt, "選這個幣別")
	tt.Frame()
	if got := a.state.Entry.Amount.Currency; got != "USD" {
		t.Errorf("往上拖 2 列後選到 %s，要 USD", got)
	}
}

func TestCancellingTheWheelKeepsTheCurrency(t *testing.T) {
	a, tt := currencyWheel(t)
	click(t, tt, "JPY 日圓 ¥")
	click(t, tt, "取消")
	tt.Frame()
	if a.currencyOpen.Peek() {
		t.Error("取消後幣別的視窗還開著")
	}
	access(t, tt, "幣別 TWD")
}

func TestAPressedOperatorStaysLitAndOKBecomesEquals(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "8", "+")
	if !access(t, tt, "+").Checked || access(t, tt, "−").Checked {
		t.Error("按了「+」，「+」沒有亮或別的運算鍵亮了")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "OK"); ok {
		t.Error("有運算時計算機還是 OK")
	}
	tap(t, tt, "2", "=")
	if access(t, tt, "+").Checked {
		t.Error("按了「=」，「+」還亮著")
	}
	wantTexts(t, tt, "OK")
}

func TestTypingAnExistingMerchantChoosesItWithoutSending(t *testing.T) {
	a, tt := usedApp(t)
	hidePad(t, tt)
	tap(t, tt, "店家", "搜尋或新增店家")
	tt.Type("全家")
	tt.Frame()
	noButtons(t, tt, "新增「全家」")
	before := len(jobs(a).jobs)
	click(t, tt, "選 全家")
	tt.Frame()
	if sh := a.sheetSig.Peek(); sh != sheetNone {
		t.Errorf("選了店家後 sheet %v", sh)
	}
	if n := len(jobs(a).jobs) - before; n != 0 {
		t.Errorf("選已有的店家送出 %d 個工作", n)
	}
	wantMerchant(t, tt, "全家")
}

func TestTheItemRowShowsOnlyTheChipsThatFitAndMoreShowsEveryItem(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseSubcategory("lunch")
	var uses []rules.ItemUse
	for i := range 20 {
		date := today
		uses = append(uses, rules.ItemUse{Item: fmt.Sprint("便當", i), Count: 20 - i, LastDate: &date})
	}
	a.state.SetItemUsage("lunch", rules.ItemUsage{Items: uses})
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

func wantMerchant(t *testing.T, tt *appTester, name string) {
	t.Helper()
	click(t, tt, "店家")
	tt.Frame()
	if !access(t, tt, "選 "+name).Checked {
		t.Errorf("店家頁沒有勾選 %s", name)
	}
	click(t, tt, "返回")
	tt.Frame()
}
