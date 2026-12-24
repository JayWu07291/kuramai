package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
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

func TestAMerchantRowSaysItsLastSubcategoryAndItem(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	if got := a.EntryState.Entry.Get().MerchantNote("bakery"); got != "上次：公車・可頌" {
		t.Errorf("麵包店的說明 %q，要 上次：公車・可頌", got)
	}
	if got := a.EntryState.Entry.Get().MerchantNote("dintaifung"); got != "" {
		t.Errorf("沒有上次紀錄的店家說明 %q，要空的", got)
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
