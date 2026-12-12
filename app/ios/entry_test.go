package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTheKeypadRecordsATransactionWithTheCalculator(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "1", "0", "0", "+", "2", "0", "×", "3")
	click(t, tt, "=")
	tt.Frame()
	wantTexts(t, tt, a.state.Entry.Amount.Display())
	click(t, tt, "OK")
	tt.Frame()
	if a.state.Entry != nil {
		t.Fatalf("按了「=」和「OK」，記帳頁還開著：%s", a.state.Entry.Error)
	}
	wantTexts(t, tt, "2026 年 11 月")
}

func TestDividingByZeroShowsWhy(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "8", "÷", "0")
	click(t, tt, "=")
	tt.Frame()
	wantTexts(t, tt, "除數不能為零")
}

func TestTypingTextHidesTheKeypadAndTheAmountBringsItBack(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "品項")
	tt.Frame()
	if _, ok := tt.Find("AC"); ok {
		t.Error("打字時計算機鍵盤還在")
	}
	click(t, tt, "完成")
	tt.Frame()
	hidePad(t, tt)
	tap(t, tt, "金額")
	tt.Frame()
	if _, ok := tt.Find("AC"); !ok {
		t.Error("點金額後沒有計算機鍵盤")
	}
	if tt.Focused("品項") {
		t.Error("點金額後，品項還有焦點")
	}
}

func TestAnIncomeHasNoPaymentMethod(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "收入")
	tt.Frame()
	hidePad(t, tt)
	tap(t, tt, "存入")
	tt.Frame()
	wantTexts(t, tt, "存入", "帳戶", "玉山")
	noTexts(t, tt, "刷卡", "付款方式")
}

func TestATransferHasTwoAccountsAndNoMerchantOrSubcategory(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "轉帳")
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "轉出", "轉入", "對調轉出和轉入")
	noTexts(t, tt, "店家", "新增子類別", "付款")
}

func TestAnInputErrorIsShownInTheEntryWithoutSending(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseSubcategory("")
	tap(t, tt, "9", "OK")
	tt.Frame()
	wantPrefix(t, tt, "沒有存成：")
	tap(t, tt, "關閉")
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月")
}

func TestTheEntryDateMovesByOneDay(t *testing.T) {
	_, tt := entryApp(t)
	tt.Frame()
	before := tt.Texts()
	tap(t, tt, "後一天")
	tt.Frame()
	if after := tt.Texts(); slices.Equal(before, after) {
		t.Errorf("點「後一天」後畫面沒有變：texts %q", after)
	}
}

func TestTheKeypadComesBackWhenTheItemInputIsDone(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "品項")
	tt.Frame()
	tt.Type("湯")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if tt.Focused("品項") {
		t.Error("按「完成」後，品項還有焦點")
	}
	if _, ok := tt.Find("OK"); !ok {
		t.Error("品項打完按「完成」後，沒有計算機和 OK")
	}
}

func TestClosingTheEntryClosesItsSheet(t *testing.T) {
	a, tt := entryApp(t)
	hidePad(t, tt)
	click(t, tt, "標籤")
	tt.Frame()
	a.state.CloseEntry()
	tt.Frame()
	click(t, tt, "記一筆")
	useSettings(a, entrySettings())
	tt.Frame()
	if a.sheetSig.Peek() != sheetNone {
		t.Errorf("重新打開記帳頁，上次的 sheet %v 還開著", a.sheetSig.Peek())
	}
}

func TestATapAboveTheItemInputFinishesTyping(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "品項")
	tt.Type("湯")
	tt.Frame()
	tt.ClickAt(ui.Point{X: 200, Y: 200})
	tt.Frame()
	if a.sheetSig.Peek() != sheetNone {
		t.Errorf("點輸入列上面後 sheet %v", a.sheetSig.Peek())
	}
	wantTexts(t, tt, "湯", "AC")
}
