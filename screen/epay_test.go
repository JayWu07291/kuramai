package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func yenEPay(t *testing.T) *screen.App {
	t.Helper()
	a := fxEntry(t)
	e := a.Entry
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	e.ChooseCurrency("JPY")
	press(e, "1", "0", "0", "0")
	return a
}

func TestAForeignEPayAsksForTheTWDTakenFromTheAccount(t *testing.T) {
	a := yenEPay(t)
	if got := a.Entry.SecondLabel(); got != "實際扣款 NT$" {
		t.Errorf("第 2 個金額叫 %q，要 實際扣款 NT$", got)
	}
}

func TestTheTWDTakenIsPrefilledAtTheMarketRate(t *testing.T) {
	a := yenEPay(t)
	currency, date, ok := a.Entry.RateWanted()
	if !ok || currency != "JPY" || date != today {
		t.Fatalf("沒有要 JPY %s 的市場匯率：%s %s %v", today, currency, date, ok)
	}
	a.EntryRateRead("JPY", today, 0.215, nil)
	if got := a.Entry.Second.Display(); got != "215" {
		t.Errorf("實際扣款 %q，要 215", got)
	}
	press(a.Entry, "0")
	if got := a.Entry.Second.Display(); got != "2,150" {
		t.Errorf("金額改成 10,000 後實際扣款 %q，要 2,150", got)
	}
}

func TestOKOnTheAmountMovesToTheTWDTakenAndOKThereSaves(t *testing.T) {
	a := yenEPay(t)
	a.EntryRateRead("JPY", today, 0.215, nil)
	if _, ok := a.EntrySave(noon(), noSave); ok || !a.Entry.SecondActive {
		t.Fatalf("按 OK 後存了 %v，在實際扣款 %v", ok, a.Entry.SecondActive)
	}
	if got := savedEntry(t, a).(rules.Expense); got.Amount != 1_000_000 || got.HomeAmount != 215_000 {
		t.Errorf("記下 %+v", got)
	}
}

func TestClearingTheTWDTakenLeavesItBlank(t *testing.T) {
	a := yenEPay(t)
	a.EntryRateRead("JPY", today, 0.215, nil)
	a.Entry.ChooseSecond(true)
	press(a.Entry, screen.KeyClear)
	a.Entry.ChooseSecond(false)
	press(a.Entry, "0")
	if got := a.Entry.Second.Display(); got != "0" || a.Entry.Second.Dim() {
		t.Errorf("清掉的實際扣款 %q，淡色 %v，要留空", got, a.Entry.Second.Dim())
	}
}

func TestTheTWDTakenCaptionNamesNTDollarsOnce(t *testing.T) {
	a := yenEPay(t)
	if got := a.Entry.SecondCaption(); got != "實際扣款 NT$" {
		t.Errorf("說明 %q", got)
	}
}

func TestATypedTWDTakenStaysWhenTheAmountChanges(t *testing.T) {
	a := yenEPay(t)
	a.EntryRateRead("JPY", today, 0.215, nil)
	a.Entry.ChooseSecond(true)
	press(a.Entry, "2", "0", "0")
	a.Entry.ChooseSecond(false)
	press(a.Entry, "0")
	if got := a.Entry.Second.Display(); got != "200" {
		t.Errorf("實際扣款 %q，要留著打的 200", got)
	}
}
