package main

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func TestTheKeypadRecordsATransactionWithTheCalculator(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	tap(t, tt, "記一筆", "1", "0", "0", "+", "2", "0", "×", "3")
	click(t, tt, "=")
	tt.Frame()
	wantTexts(t, tt, "$360")
	click(t, tt, "OK")
	tt.Frame()
	wantTexts(t, tt, "送出中")
	if !access(t, tt, "OK").Disabled {
		t.Fatal("寫入完成前「OK」按鈕應鎖定不可按")
	}
	jobs(a).drain()
	tt.Advance(settleTime)
	noButtons(t, tt, "記帳")
	wantTexts(t, tt, "2026 年 11 月", "已儲存")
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
	a.state.EntryState.Entry.Peek().ChooseSubcategory("")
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
	if info, ok := tt.AccessByRole(ui.RoleTextField, "品項"); ok && info.Focused {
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
	if a.entry.sheet.Peek() != sheetNone {
		t.Errorf("重新打開記帳頁，上次的 sheet %v 還開著", a.entry.sheet.Peek())
	}
}

func TestATapAboveTheItemInputFinishesTyping(t *testing.T) {
	a, tt := entryApp(t)
	tap(t, tt, "品項")
	tt.Type("湯")
	tt.Frame()
	tt.ClickAt(ui.Point{X: 200, Y: 200})
	tt.Frame()
	if a.entry.sheet.Peek() != sheetNone {
		t.Errorf("點輸入列上面後 sheet %v", a.entry.sheet.Peek())
	}
	wantTexts(t, tt, "湯", "AC")
}

func TestEntrySubmitStaysOpenAndDisabledUntilLedgerWriteSucceeds(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	tap(t, tt, "記一筆", "午餐", "1", "2", "0")
	hidePad(t, tt)
	tap(t, tt, "付款", "玉山", "刷卡")
	jobs(a).drain()
	before := len(jobs(a).jobs)
	lunchY := access(t, tt, "午餐").Bounds.Y
	click(t, tt, "儲存")
	tt.Frame()
	wantTexts(t, tt, "送出中")
	if !access(t, tt, "儲存").Disabled {
		t.Fatal("寫入完成前「儲存」按鈕應鎖定不可按")
	}
	if !access(t, tt, "關閉").Disabled {
		t.Fatal("寫入完成前「關閉」按鈕應鎖定不可按")
	}
	if got := access(t, tt, "午餐").Bounds.Y; got != lunchY {
		t.Fatalf("送出中版面位移：午餐 Y = %v，原為 %v", got, lunchY)
	}
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Fatalf("待執行的寫入工作數 = %d，要 1", n)
	}
	click(t, tt, "儲存")
	tt.Frame()
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Fatalf("送出中再次點擊不應排入第 2 個寫入工作：%d", n)
	}
	if got := screen.LoadPreferences(a.dataDir).LastExpense; got != (screen.LastUse{}) {
		t.Fatalf("寫入完成前不應更新偏好：%+v", got)
	}
	jobs(a).drain()
	tt.Frame()
	noButtons(t, tt, "儲存")
	wantTexts(t, tt, "已儲存", "午餐")
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("帳本交易數 = %d，要 1", n)
	}
	if got := screen.LoadPreferences(a.dataDir).LastExpense; got != (screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard}) {
		t.Errorf("寫入成功後偏好 = %+v", got)
	}
}

func TestEntrySubmitRejectedByLedgerKeepsInputsAndUpdatesNoPreferences(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	opening := rules.NewTransaction{
		TxID:      rules.OpeningTxID("esun"),
		CreatedAt: noon(),
		Entry:     rules.OpeningBalance{Date: today, PaymentAccountID: "esun", Amount: 1_000_000},
	}
	if _, err := a.back.store.Commit(bg, []rules.Change{opening}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	before := liveCount(t, a)
	tap(t, tt, "記一筆", "午餐", "1", "2", "0", "品項")
	tt.Type("拉麵")
	click(t, tt, "完成")
	tt.Frame()
	hidePad(t, tt)
	tap(t, tt, "付款", "玉山", "刷卡", "備註")
	tt.Type("加蛋")
	click(t, tt, "完成")
	tt.Frame()
	tap(t, tt, "前一天", "金額")
	jobs(a).drain()
	lunchY := access(t, tt, "午餐").Bounds.Y
	click(t, tt, "OK")
	tt.Frame()
	wantTexts(t, tt, "送出中")
	if !access(t, tt, "OK").Disabled {
		t.Fatal("寫入完成前「OK」按鈕應鎖定不可按")
	}
	if !access(t, tt, "關閉").Disabled {
		t.Fatal("寫入完成前「關閉」按鈕應鎖定不可按")
	}
	if got := access(t, tt, "午餐").Bounds.Y; got != lunchY {
		t.Fatalf("送出中版面位移：午餐 Y = %v，原為 %v", got, lunchY)
	}
	a.state.CloseEntry()
	tt.Frame()
	if _, ok := tt.Find("OK"); !ok {
		t.Fatal("送出中呼叫 CloseEntry 不應關閉記帳頁")
	}
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "沒有存成：玉山的開帳日是 2026-11-12，交易日不能比它早", "$120", "拉麵", "加蛋", "玉山・刷卡", "11/11 星期三")
	noTexts(t, tt, "送出中")
	if got := access(t, tt, "午餐").Bounds.Y; got != lunchY {
		t.Fatalf("顯示錯誤訊息時版面位移：午餐 Y = %v，原為 %v", got, lunchY)
	}
	if access(t, tt, "OK").Disabled {
		t.Fatal("寫入失敗後「OK」按鈕應恢復可按")
	}
	if access(t, tt, "關閉").Disabled {
		t.Fatal("寫入失敗後「關閉」按鈕應恢復可按")
	}
	if p := a.platform.(*fakePlatform); len(p.haptics) == 0 || p.haptics[len(p.haptics)-1] != HapticError {
		t.Errorf("寫入失敗的震動回饋 = %v，要 HapticError", p.haptics)
	}
	if got := screen.LoadPreferences(a.dataDir).LastExpense; got != (screen.LastUse{}) {
		t.Errorf("寫入失敗後不應更新偏好：%+v", got)
	}
	if n := liveCount(t, a); n != before {
		t.Fatalf("寫入失敗後帳本交易數 = %d，要 %d", n, before)
	}
	tap(t, tt, "後一天", "OK")
	jobs(a).drain()
	tt.Frame()
	noButtons(t, tt, "儲存")
	wantTexts(t, tt, "已儲存", "拉麵")
	if n := liveCount(t, a); n != before+1 {
		t.Fatalf("修正重送後帳本交易數 = %d，要 %d", n, before+1)
	}
	if got := screen.LoadPreferences(a.dataDir).LastExpense; got != (screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard}) {
		t.Errorf("修正重送成功後偏好 = %+v", got)
	}
}

func TestFailedItemUsageReadRetriesWhenSubcategoryIsSelectedAgain(t *testing.T) {
	setup := func(t *testing.T) (*app, *appTester) {
		t.Helper()
		a, tt := startedApp(t, func(*app) {})
		tx := rules.NewTransaction{
			TxID:      screen.NewID(),
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date: today, SubcategoryID: "lunch", Item: "牛肉麵",
				PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 160_000, Currency: "TWD",
			},
		}
		if _, err := a.back.store.Commit(bg, []rules.Change{tx}, noon(), rules.Rates{}); err != nil {
			t.Fatal(err)
		}
		dbPath := a.back.dbPath
		if err := a.back.store.Close(); err != nil {
			t.Fatal(err)
		}
		tap(t, tt, "記一筆", "午餐")
		jobs(a).drain()
		tt.Frame()
		noTexts(t, tt, "牛肉麵")
		reopened, err := ledger.Open(bg, dbPath, ledger.OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		next := *a.back
		next.store = reopened
		a.back = &next
		a.setBackend(&next)
		return a, tt
	}

	t.Run("re-tap same subcategory", func(t *testing.T) {
		a, tt := setup(t)
		tap(t, tt, "午餐")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "常用品項：牛肉麵")
	})

	t.Run("switch away and back", func(t *testing.T) {
		a, tt := setup(t)
		tap(t, tt, "晚餐")
		jobs(a).drain()
		tap(t, tt, "午餐")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "常用品項：牛肉麵")
	})
}

func TestEntryControlsAreDisabledWhileSending(t *testing.T) {
	t.Run("expense", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		tap(t, tt, "記一筆", "午餐", "1", "2", "0", "品項")
		tt.Type("拉麵")
		click(t, tt, "完成")
		tt.Frame()
		hidePad(t, tt)
		tap(t, tt, "付款", "玉山", "刷卡", "金額")
		jobs(a).drain()
		click(t, tt, "OK")
		tt.Frame()
		wantTexts(t, tt, "送出中")
		for _, name := range []string{
			"OK", "關閉", "類別和標籤",
			"支出", "收入", "轉帳",
			"新增子類別", "午餐", "晚餐",
			"7", "AC", "退格", "+",
			"幣別 TWD", "金額", "品項",
			"前一天", "後一天", "交易日 今日 2026/11/12 星期四，選擇日期",
			"付款", "店家", "標籤", "備註",
		} {
			if !access(t, tt, name).Disabled {
				t.Errorf("送出期間 %q 應為 Disabled", name)
			}
		}
		for _, name := range []string{"收入", "9", "晚餐", "後一天", "付款"} {
			_ = tt.Click(name)
		}
		tt.Frame()
		wantTexts(t, tt, "$120", "拉麵", "玉山・刷卡", "今日 2026/11/12 星期四")
		if got := access(t, tt, "支出"); !got.Checked && !got.Selected {
			t.Fatalf("送出期間「支出」選取狀態被改動：%+v", got)
		}
		if got := access(t, tt, "午餐"); !got.Checked {
			t.Fatalf("送出期間「午餐」選取狀態被改動：%+v", got)
		}
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "已儲存", "拉麵", "$-120")
	})
	t.Run("transfer", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		tap(t, tt, "記一筆", "轉帳")
		tt.Frame()
		tt.Advance(settleTime)
		fromRow, ok := tt.Find("玉山")
		if !ok {
			t.Fatal("找不到轉出帳戶玉山")
		}
		swap := access(t, tt, "對調轉出和轉入").Bounds
		tt.ClickAt(ui.Point{X: fromRow.X + fromRow.W/2, Y: swap.Y + swap.H + 38})
		tt.Frame()
		tap(t, tt, "3", "0", "0")
		jobs(a).drain()
		click(t, tt, "OK")
		tt.Frame()
		wantTexts(t, tt, "送出中")
		for _, name := range []string{"OK", "支出", "收入", "轉帳", "對調轉出和轉入", "7", "AC"} {
			if !access(t, tt, name).Disabled {
				t.Errorf("送出期間 %q 應為 Disabled", name)
			}
		}
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "已儲存")
	})
}
