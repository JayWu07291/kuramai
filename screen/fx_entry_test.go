package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func fxSettings() rules.Settings {
	s := entrySettings()
	s.PaymentAccounts = append(slices.Clone(s.PaymentAccounts), rules.PaymentAccount{ID: "jpy-bank", Name: "日圓活存", Kind: rules.AccountBank, Currency: "JPY", SortOrder: 5})
	return s
}

func fxEntry(t *testing.T) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	useSettings(a, fxSettings())
	a.EntryState.Entry.Get().ChooseSubcategory("lunch")
	return a
}

func savedEntry(t *testing.T, a *screen.App) rules.Entry {
	t.Helper()
	return save(t, a).Changes[0].(rules.NewTransaction).Entry
}

func TestYenTakesDecimals(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("esun")
	a.EntryState.Entry.Get().ChooseCurrency("JPY")
	press(a.EntryState.Entry.Get(), "1", "2", ".", "5")
	if got := savedEntry(t, a).(rules.Expense); got.Currency != "JPY" || got.Amount != 12_500 {
		t.Errorf("記下 %s %d，要 JPY 12500", got.Currency, got.Amount)
	}
}

func TestChangingTheCurrencyKeepsAnAmountWithDecimals(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("esun")
	a.EntryState.Entry.Get().ChooseCurrency("USD")
	press(a.EntryState.Entry.Get(), "1", "2", ".", "5")
	a.EntryState.Entry.Get().ChooseCurrency("JPY")
	if a.EntryState.Entry.Get().Amount.Display() != "12.5" || a.EntryState.Entry.Get().Amount.Currency.Get() != "JPY" {
		t.Errorf("JPY 的金額是 %q，要 12.5", a.EntryState.Entry.Get().Amount.Display())
	}
}

func TestACurrencyChoiceShowsItsCodeChineseNameAndSymbol(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("esun")
	got := names(a.EntryState.Entry.Get().Currencies())
	for _, want := range []string{"TWD 新台幣 $", "JPY 日圓 ¥", "KRW 韓元 ₩", "GBP 英鎊 £"} {
		if !slices.Contains(got, want) {
			t.Errorf("幣別沒有 %q：%q", want, got)
		}
	}
}

func TestAnAccountInAForeignCurrencyFixesTheCurrency(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("jpy-bank")
	if a.EntryState.Entry.Get().Amount.Currency.Get() != "JPY" || a.EntryState.Entry.Get().Currencies() != nil {
		t.Errorf("幣別 %s，可選 %q", a.EntryState.Entry.Get().Amount.Currency.Get(), names(a.EntryState.Entry.Get().Currencies()))
	}
}

func TestAForeignEPayFromAHomeBankAccountIsSavedWithItsTWDAmount(t *testing.T) {
	a := fxEntry(t)
	e := a.EntryState.Entry.Get()
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	e.ChooseCurrency("JPY")
	press(e, "1", "8", "0", "0")
	e.ChooseSecond(true)
	press(e, "4", "0", "0")
	got := savedEntry(t, a).(rules.Expense)
	if got.Amount != 1_800_000 || got.Currency != "JPY" || got.HomeAmount != 400_000 {
		t.Errorf("記下 %+v", got)
	}
}

func TestAYenEPayFromAYenAccountIsSavedWithoutAHomeAmount(t *testing.T) {
	a := fxEntry(t)
	e := a.EntryState.Entry.Get()
	e.ChooseAccount("jpy-bank")
	e.ChooseMethod(rules.MethodEPay)
	if e.HasSecond() {
		t.Error("日圓活存付日圓有第 2 個金額")
	}
	press(e, "1", "8", "0", "0")
	got := savedEntry(t, a).(rules.Expense)
	if got.Amount != 1_800_000 || got.Currency != "JPY" || got.HomeAmount != 0 || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %+v", got)
	}
}

func TestAYenAccountCanTransferToYenCash(t *testing.T) {
	a := fxEntry(t)
	e := a.EntryState.Entry.Get()
	e.ChooseKind(rules.KindTransfer)
	e.ChooseAccount("jpy-bank")
	e.ChooseToAccount("cash-jpy")
	if e.HasSecond() || e.Amount.Currency.Get() != "JPY" {
		t.Errorf("第 2 個金額 %v，幣別 %s", e.HasSecond(), e.Amount.Currency.Get())
	}
	press(e, "5", "0", "0", "0")
	got := savedEntry(t, a).(rules.Transfer)
	if got.FromAccountID != "jpy-bank" || got.ToAccountID != "cash-jpy" || got.Amount != 5_000_000 || got.ToAmount != 0 {
		t.Errorf("記下 %+v", got)
	}
}

func TestAnExchangeShowsTheRateOfItsTwoAmounts(t *testing.T) {
	a := fxEntry(t)
	e := a.EntryState.Entry.Get()
	e.ChooseKind(rules.KindTransfer)
	e.ChooseAccount("esun")
	e.ChooseToAccount("cash-jpy")
	press(e, "1", "4", "5", "0", "0")
	e.ChooseSecond(true)
	press(e, "5", "0", "0", "0", "0")
	if got := e.ExchangeRate(); got != "1 JPY = 0.29 TWD" {
		t.Errorf("匯率 %q", got)
	}
	if got := savedEntry(t, a).(rules.Transfer); got.Amount != 14_500_000 || got.ToAmount != 50_000_000 {
		t.Errorf("記下 %+v", got)
	}
}

func exchangeBack(t *testing.T) *screen.App {
	t.Helper()
	return editing(t, stored(t, "tx", rules.Transfer{
		Date: "2026-11-11", FromAccountID: "cash-jpy", ToAccountID: "esun", Amount: 10_000_000, ToAmount: 3_000_000,
	}, "JPY"))
}

func TestEditingAnExchangeBackShowsItsGainOrLoss(t *testing.T) {
	a := exchangeBack(t)
	if got := a.EntryState.Entry.Get().FxGainLoss(); got != "匯兌損益 +NT$900" {
		t.Errorf("匯兌損益 %q", got)
	}
}

func TestAChangedExchangeBackShowsNoGainOrLoss(t *testing.T) {
	for name, change := range map[string]func(*screen.Entry){
		"金額": func(e *screen.Entry) { press(e, screen.KeyBack) },
		"換到的金額": func(e *screen.Entry) {
			e.ChooseSecond(true)
			press(e, screen.KeyBack)
		},
		"帳戶": func(e *screen.Entry) { e.ChooseToAccount("cash") },
	} {
		t.Run(name, func(t *testing.T) {
			a := exchangeBack(t)
			change(a.EntryState.Entry.Get())
			if got := a.EntryState.Entry.Get().FxGainLoss(); got != "" {
				t.Errorf("匯兌損益 %q", got)
			}
		})
	}
}

func yenPayment(t *testing.T, yen ...screen.CalcKey) *screen.App {
	t.Helper()
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("cash-jpy")
	press(a.EntryState.Entry.Get(), yen...)
	return a
}

func TestAForeignAccountPaymentUsesMarketRate(t *testing.T) {
	a := yenPayment(t, "1", "0", "0", "0")
	if currency, date, ok := a.EntryState.Entry.Get().RateWanted(); !ok || currency != "JPY" || date != today {
		t.Fatalf("要的匯率 %s %s %v", currency, date, ok)
	}
	if got := a.EntryState.Entry.Get().Converted(); got != "≈ NT$…・市場匯率" {
		t.Errorf("匯率還沒取得時，換算 %q", got)
	}
	a.EntryRateRead("JPY", today, 0.2134, nil)
	if got := a.EntryState.Entry.Get().Converted(); got != "≈ NT$213.4・市場匯率" {
		t.Errorf("換算 %q", got)
	}
	if _, _, ok := a.EntryState.Entry.Get().RateWanted(); ok {
		t.Error("取得匯率後還要匯率")
	}
}

func TestAForeignPaymentFromAHomeAccountIsAnEstimate(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("esun")
	a.EntryState.Entry.Get().ChooseCurrency("JPY")
	press(a.EntryState.Entry.Get(), "1", "0", "0", "0")
	a.EntryRateRead("JPY", today, 0.2134, nil)
	if got := a.EntryState.Entry.Get().Converted(); got != "≈ NT$213.4・估算" {
		t.Errorf("換算 %q", got)
	}
}

func TestForeignIncomeIsAnEstimateOnlyInAHomeAccount(t *testing.T) {
	for account, want := range map[string]string{"esun": "≈ NT$213.4・估算", "cash-jpy": "≈ NT$213.4・市場匯率"} {
		t.Run(account, func(t *testing.T) {
			a := fxEntry(t)
			a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
			a.EntryState.Entry.Get().ChooseAccount(account)
			a.EntryState.Entry.Get().ChooseCurrency("JPY")
			press(a.EntryState.Entry.Get(), "1", "0", "0", "0")
			a.EntryRateRead("JPY", today, 0.2134, nil)
			if got := a.EntryState.Entry.Get().Converted(); got != want {
				t.Errorf("換算 %q，要 %q", got, want)
			}
		})
	}
}

func TestOfflineTheTWDAmountIsCalculatedLater(t *testing.T) {
	a := yenPayment(t, "1", "0", "0", "0")
	a.CameOnline(false)
	if got := a.EntryState.Entry.Get().Converted(); got != "上線後計算" {
		t.Errorf("離線時換算 %q", got)
	}
	if _, _, ok := a.EntryState.Entry.Get().RateWanted(); ok {
		t.Error("離線時還要匯率")
	}
}

func TestAHomeCurrencyEntryShowsNoConversion(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("esun")
	press(a.EntryState.Entry.Get(), "9", "0")
	if got := a.EntryState.Entry.Get().Converted(); got != "" {
		t.Errorf("換算 %q", got)
	}
}

func TestATWDAmountKeepsItsDecimals(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("esun")
	press(a.EntryState.Entry.Get(), "9", ".", "5")
	if got := savedEntry(t, a).(rules.Expense); got.Amount != 9_500 {
		t.Errorf("記下 %d，要 9500", got.Amount)
	}
}

func TestAForeignRefundOnAHomeAccountIsANegativeEstimate(t *testing.T) {
	a := fxEntry(t)
	a.EntryState.Entry.Get().ChooseAccount("esun")
	a.EntryState.Entry.Get().ChooseCurrency("JPY")
	press(a.EntryState.Entry.Get(), "1", "0", "0", "0", screen.KeyMinus, "4", "0", "0", "0", screen.KeyEquals)
	a.EntryRateRead("JPY", today, 0.2134, nil)
	if got := a.EntryState.Entry.Get().Converted(); got != "≈ NT$-640.2・估算" {
		t.Errorf("換算 %q", got)
	}
}
