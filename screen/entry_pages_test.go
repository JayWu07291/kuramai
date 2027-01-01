package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func TestAnItemRowSaysItsLastAmountAndAccount(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	var details []string
	for _, r := range a.EntryState.Entry.Get().FrequentItems() {
		details = append(details, r.Detail)
	}
	if want := []string{"上次 $160・玉山", "上次 $120・現金"}; !slices.Equal(details, want) {
		t.Errorf("品項的說明 %q，要 %q", details, want)
	}
}

func TestAMerchantRowSaysWhatChoosingItFills(t *testing.T) {
	for name, tc := range map[string]struct {
		merchant string
		act      func(e *screen.Entry)
		want     string
	}{
		"沒有選過欄位":     {"bakery", func(*screen.Entry) {}, "帶入：公車・玉山・刷卡・可頌"},
		"選過子類別":      {"bakery", func(e *screen.Entry) { e.ChooseSubcategory("lunch") }, "帶入：玉山・刷卡・可頌"},
		"點了已經亮著的子類別": {"bakery", func(e *screen.Entry) { e.ChooseSubcategory(e.SubcategoryID.Get()) }, "帶入：玉山・刷卡・可頌"},
		"選過付款帳戶":     {"bakery", func(e *screen.Entry) { e.ChooseAccount("cash") }, "帶入：公車・可頌"},
		"輸入過品項":      {"bakery", func(e *screen.Entry) { e.TypeItem("吐司") }, "帶入：公車・玉山・刷卡"},
		"清空過品項":      {"bakery", func(e *screen.Entry) { e.TypeItem("吐司"); e.TypeItem("") }, "帶入：公車・玉山・刷卡・可頌"},
		"已經選了這家":     {"bakery", func(e *screen.Entry) { e.ChooseMerchant("bakery") }, "帶入：公車・玉山・刷卡・可頌"},
		"全部選過": {"bakery", func(e *screen.Entry) {
			e.ChooseSubcategory("lunch")
			e.ChooseAccount("cash")
			e.TypeItem("吐司")
		}, "保留已選欄位"},
		"沒有紀錄的店家": {"dintaifung", func(*screen.Entry) {}, ""},
		"收入":      {"bakery", func(e *screen.Entry) { e.ChooseKind(rules.KindIncome) }, ""},
		"轉帳":      {"bakery", func(e *screen.Entry) { e.ChooseKind(rules.KindTransfer) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEntry(t, screen.Preferences{}).EntryState.Entry.Get()
			tc.act(e)
			if got := e.MerchantNote(tc.merchant); got != tc.want {
				t.Errorf("說明 %q，要 %q", got, tc.want)
			}
		})
	}
}

func TestAMerchantRowNamesAnItemLikeItsSubcategoryOnce(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	a.ApplySettings(entrySettings(), rules.Uses{}, rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{"dintaifung": {SubcategoryID: "lunch", Item: "午餐"}}})
	e := a.EntryState.Entry.Get()
	if got := e.MerchantNote("dintaifung"); got != "帶入：午餐" {
		t.Errorf("說明 %q，要只寫一次午餐", got)
	}
	if got := e.MerchantNote("bakery"); got != "" {
		t.Errorf("交易都刪除的店家說明 %q，要空的", got)
	}
}

func TestAnEditedTransactionFillsNothingFromAMerchant(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	if got := a.EntryState.Entry.Get().MerchantNote("bakery"); got != "" {
		t.Errorf("修改交易時店家的說明 %q，要空的", got)
	}
}

func TestAMerchantRowFollowsLockingAFieldWithoutChangingIt(t *testing.T) {
	e := newEntry(t, screen.Preferences{}).EntryState.Entry.Get()
	tt := ui.NewTester(func() { ui.Text(func() string { return e.MerchantNote("bakery") }) }, 400, 100)
	tt.Frame()
	if !tt.HasText("帶入：公車・玉山・刷卡・可頌") {
		t.Fatalf("說明 %q", e.MerchantNote("bakery"))
	}
	e.ChooseSubcategory(e.SubcategoryID.Peek())
	tt.Frame()
	if !tt.HasText("帶入：玉山・刷卡・可頌") {
		t.Error("鎖定已經亮著的子類別後，畫面上的說明沒有更新")
	}
}

func TestThePaymentPageListsEachAccountWithItsKindAndCurrency(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	want := []screen.AccountChoice{
		{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD"},
		{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD"},
		{ID: "cash-jpy", Name: "現金（JPY）", Kind: rules.AccountCash, Currency: "JPY"},
	}
	if got := a.EntryState.Entry.Get().PayAccounts(); !slices.Equal(got, want) {
		t.Errorf("付款帳戶 %+v，要 %+v", got, want)
	}
}

func TestTheDatePillNamesTodayAndTheFullDate(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	if got := a.EntryState.Entry.Get().DateTitle(); got != "今日 2026/11/12 星期四" {
		t.Errorf("今天的日期列 %q", got)
	}
	a.EntryState.Entry.Get().ShiftDate(-1)
	if got := a.EntryState.Entry.Get().DateTitle(); got != "2026/11/11 星期三" {
		t.Errorf("昨天的日期列 %q", got)
	}
}

func TestPickingADateInThePickerMovesTheEntryThere(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().ChooseDate("2026-11-01")
	if a.EntryState.Entry.Get().Date.Get() != "2026-11-01" {
		t.Errorf("交易日 %s，要 2026-11-01", a.EntryState.Entry.Get().Date.Get())
	}
	a.EntryState.Entry.Get().ChooseDate("不是日期")
	if a.EntryState.Entry.Get().Date.Get() != "2026-11-01" {
		t.Errorf("選了不是日期的值後交易日 %s，要留在 2026-11-01", a.EntryState.Entry.Get().Date.Get())
	}
}
