package main

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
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
	if got := a.state.Unsent(); got != 1 {
		t.Errorf("待送出 %d 筆，要 1 筆", got)
	}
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
	tap(t, tt, "收入", "付款")
	tt.Frame()
	wantTexts(t, tt, "存入帳戶")
	noTexts(t, tt, "刷卡", "付款方式")
}

func TestATransferHasTwoAccountsAndNoMerchantOrSubcategory(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "轉帳")
	tt.Frame()
	wantTexts(t, tt, "轉出帳戶", "轉入帳戶")
	noTexts(t, tt, "店家", "新增子類別", "付款")
}

func TestAnInputErrorIsShownInTheEntryWithoutSending(t *testing.T) {
	a, tt := entryApp(t)
	a.state.Entry.ChooseSubcategory("")
	tap(t, tt, "9", "OK")
	tt.Frame()
	wantPrefix(t, tt, "沒有存成：")
	tap(t, tt, "返回")
	tt.Frame()
	wantTexts(t, tt, "月支出")
}

func TestATransactionThatFailedLeavesTheListAndShowsWhy(t *testing.T) {
	_, tt := failedApp(t, func(o *screen.Outgoing) { o.Error = "子類別已封存" })
	wantTexts(t, tt, "送出失敗：晚餐 TWD 80", "子類別已封存")
}

func TestAFailedTransactionCanBeChangedAndSavedAgain(t *testing.T) {
	_, tt := failedApp(t, nil)
	tap(t, tt, "修改")
	tt.Frame()
	wantTexts(t, tt, "80")
	if _, ok := tt.Find("OK"); !ok {
		t.Errorf("「修改」沒有打開記帳頁：texts %q", tt.Texts())
	}
}

func TestManyFailedTransactionsLeaveTheTabsAndTheNextEntryInReach(t *testing.T) {
	a, tt := failedApp(t, nil)
	for range 8 {
		a.state.OpenEntry(today)
		a.state.EntrySettingsRead(entrySettings(), nil)
		a.state.Entry.Press("8")
		a.state.Entry.ChooseSubcategory("dinner")
		sub, ok := a.state.EntrySave(noon(), a.savePreferences)
		if !ok {
			t.Fatalf("不能儲存：%s", a.state.Entry.Error)
		}
		a.state.EntrySent(sub.ID, 0, errors.New("連不上"))
	}
	tt.Frame()
	click(t, tt, "設定")
	click(t, tt, "首頁")
	click(t, tt, "記一筆")
}

func TestAFailureIsVisibleWhenTheHomeListIsScrolled(t *testing.T) {
	a, tt := entryApp(t)
	m := syncer.Month{Settings: entrySettings()}
	for range 40 {
		var tx rules.StoredTransaction
		if err := json.Unmarshal([]byte(`{"kind":"expense","date":"2026-11-11","item":"小籠包","input":{"kind":"expense"}}`), &tx); err != nil {
			t.Fatal(err)
		}
		tx.ID = syncer.NewID()
		m.Transactions = append(m.Transactions, tx)
	}
	a.state.HomeRead("2026-11", m, nil)
	a.state.Entry.Press("8")
	a.state.Entry.ChooseSubcategory("dinner")
	sub, ok := a.state.EntrySave(noon(), a.savePreferences)
	if !ok {
		t.Fatalf("不能儲存：%s", a.state.Entry.Error)
	}
	tt.Frame()
	tt.Scroll(ui.Point{X: 200, Y: 600}, 0, 600)
	a.state.EntrySent(sub.ID, 0, errors.New("連不上"))
	tt.Frame()
	if r, ok := tt.Find("有 1 筆送出失敗，請看列表最上面。"); !ok || r.H == 0 {
		t.Errorf("看不到失敗的提示：%v", r)
	}
}

func TestAFailedTransactionCanBeDropped(t *testing.T) {
	_, tt := failedApp(t, nil)
	tap(t, tt, "丟棄")
	tt.Frame()
	noTexts(t, tt, "送出失敗：晚餐 TWD 80", "有 1 筆送出失敗，請看列表最上面。")
}

func TestAnUnknownResultSendsTheSameTransactionAgain(t *testing.T) {
	_, tt := failedApp(t, func(o *screen.Outgoing) { o.Unconfirmed = true })
	wantTexts(t, tt, "不知道有沒有存到：晚餐 TWD 80")
	noButtons(t, tt, "修改")
	if _, ok := tt.Find("重試"); !ok {
		t.Error("沒有「重試」")
	}
}

func TestATransactionWithAnUnknownResultCanBeAbandoned(t *testing.T) {
	_, tt := failedApp(t, func(o *screen.Outgoing) { o.Unconfirmed = true })
	tap(t, tt, "丟棄")
	tt.Frame()
	noTexts(t, tt, "不知道有沒有存到：晚餐 TWD 80", "有 1 筆送出失敗，請看列表最上面。")
}

func TestLoggingOutWithUnsentTransactionsAsksFirst(t *testing.T) {
	a, tt := failedApp(t, nil)
	tap(t, tt, "設定")
	wantTexts(t, tt, "有 1 筆送出失敗，請看首頁。")
	tap(t, tt, "登出")
	tt.Frame()
	wantTexts(t, tt, "還有 1 筆排隊中的交易沒送出")
	tap(t, tt, "取消登出")
	tt.Frame()
	noTexts(t, tt, "還有 1 筆排隊中的交易沒送出")

	tap(t, tt, "登出")
	tt.Frame()
	tap(t, tt, "丟棄這些交易並登出")
	tt.Frame()
	if a.state.Unsent() != 0 || a.state.LogoutWarning != "" {
		t.Errorf("還有 %d 筆、警告 %q", a.state.Unsent(), a.state.LogoutWarning)
	}
}

func TestAFailedTransactionCanBeRetried(t *testing.T) {
	a, tt := failedApp(t, nil)
	tap(t, tt, "重試")
	tt.Frame()
	if len(a.state.Failed()) != 0 || a.state.Unsent() != 1 {
		t.Errorf("送出失敗 %d 筆、沒有送出 %d 筆", len(a.state.Failed()), a.state.Unsent())
	}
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
	click(t, tt, "標籤")
	tt.Frame()
	a.state.CloseEntry()
	tt.Frame()
	click(t, tt, "記一筆")
	a.state.EntrySettingsRead(entrySettings(), nil)
	tt.Frame()
	if a.sheet != sheetNone {
		t.Errorf("重新打開記帳頁，上次的 sheet %v 還開著", a.sheet)
	}
}

func TestThePanelChipsCanBeTappedWhileTypingTheItem(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "品項")
	tt.Type("湯")
	tt.Frame()
	click(t, tt, "標籤")
	tt.Frame()
	if a.sheet != sheetTags {
		t.Errorf("打品項時點「標籤」，sheet %v", a.sheet)
	}
}
