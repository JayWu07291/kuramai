package screen_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func savedAccount(t *testing.T, a *screen.App) rules.PaymentAccount {
	t.Helper()
	sub, ok := a.AccountSave()
	if !ok {
		t.Fatalf("不能儲存帳戶：%s", a.AccountForm.Change.Error)
	}
	a.ChangeSent(sub.ID, nil)
	return sub.Changes[0].(rules.SavePaymentAccount).Account
}

func TestAnAccountsCurrencyCannotChangeAfterItIsCreated(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenAccountForm("cash-jpy")
	a.AccountForm.ChooseCurrency("TWD")
	if got := a.AccountForm.Currencies(); len(got) != 1 || got[0] != "JPY" {
		t.Errorf("可選的幣別 %v，要只有 JPY", got)
	}
	if got := savedAccount(t, a); got.Currency != "JPY" {
		t.Errorf("儲存的幣別 %s，要 JPY", got.Currency)
	}
}

func TestANewAccountChoosesItsCurrency(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenAccountForm("")
	a.AccountForm.Name = "美元帳戶"
	a.AccountForm.ChooseCurrency("USD")
	if got := savedAccount(t, a); got.Currency != "USD" || got.Name != "美元帳戶" {
		t.Errorf("儲存的帳戶 %+v，要美元帳戶", got)
	}
}

func TestANewAccountHasTheDefaultIconOfItsKind(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	for isCash, want := range map[bool]string{true: "wallet", false: "landmark"} {
		a.OpenAccountForm("")
		a.AccountForm.Name = "新帳戶"
		a.AccountForm.ChooseCash(isCash)
		if got := savedAccount(t, a); got.Icon != want || got.IsCash != isCash {
			t.Errorf("現金帳戶 %v 的圖示 %q，要 %q", isCash, got.Icon, want)
		}
	}
}

func TestANewAccountComesLast(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenAccountForm("")
	a.AccountForm.Name = "郵局"
	if got := savedAccount(t, a); got.SortOrder != 4 {
		t.Errorf("順序 %d，要排在順序 3 的帳戶之後（4）", got.SortOrder)
	}
}

func sendAccountChange(t *testing.T, a *screen.App, s *syncer.Sync, sub syncer.Submission, ok bool) {
	t.Helper()
	if !ok {
		t.Fatal("沒有可以送出的修改")
	}
	_, err := s.Send(t.Context(), sub)
	a.ChangeSent(sub.ID, err)
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnArchivedAccountIsNotAChoiceOnTheEntry(t *testing.T) {
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	a.AccountsRead(s.ReadAccounts(t.Context()))
	a.OpenAccountForm("esun")
	sub, ok := a.AccountArchive(true)
	sendAccountChange(t, a, s, sub, ok)
	a.OpenEntry(today)
	a.EntrySettingsCached(s.CachedSettings())
	if got := names(a.Entry.Accounts()); slices.Contains(got, "玉山") {
		t.Errorf("記帳頁的帳戶 %v 有封存的玉山", got)
	}
	if a.AccountForm != nil {
		t.Error("封存送出後，帳戶表單沒有關閉")
	}
}

func TestAccountChangesAreDisabledOffline(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.CameOnline(false)
	if a.CanChangeAccounts() {
		t.Error("離線時可以修改帳戶")
	}
	a.OpenAccountForm("esun")
	if _, ok := a.AccountSave(); ok {
		t.Error("離線時可以儲存帳戶")
	}
	if _, ok := a.AccountArchive(true); ok {
		t.Error("離線時可以封存帳戶")
	}
	if a.AccountForm.Change.Error == "" {
		t.Error("離線時沒有說明要連線")
	}
}

func TestHomeCurrencyAccountShowsItsOpeningBalanceAndOpeningDate(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	for id, want := range map[string]string{
		"cash": "期初 TWD 1,000・2026-11-01",
		"esun": "還沒設定期初餘額",
	} {
		if got := account(t, a, id).Opening; got != want {
			t.Errorf("%s 的期初餘額 %q，要 %q", id, got, want)
		}
	}
}

func TestAnAccountWithoutReadOpeningBalancesShowsADash(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsRead(syncer.Accounts{PaymentAccounts: []rules.PaymentAccount{{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true}}}, nil)
	if got := account(t, a, "cash").Opening; got != screen.Unknown {
		t.Errorf("期初餘額 %q，要 %q", got, screen.Unknown)
	}
}

func TestForeignAccountShowsItsOpeningBalanceInItsSettings(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsRead(syncer.Accounts{
		PaymentAccounts: []rules.PaymentAccount{{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true}},
		Openings:        map[string]syncer.Opening{"cash-jpy": {Date: "2026-10-01", Amount: 2_900_000, OrigAmount: 10_000_000}},
	}, nil)
	if got := account(t, a, "cash-jpy").Opening; got != "" {
		t.Errorf("外幣帳戶的列顯示期初餘額 %q", got)
	}
	a.OpenAccountForm("cash-jpy")
	if got, want := a.AccountForm.Opening, "期初 JPY 10,000・台幣成本 TWD 2,900・2026-10-01"; got != want {
		t.Errorf("帳戶設定的期初餘額 %q，要 %q", got, want)
	}
}

func savedOpening(t *testing.T, a *screen.App) rules.Change {
	t.Helper()
	sub, ok := a.OpeningSave(noon())
	if !ok {
		t.Fatalf("不能儲存期初餘額：%s", a.OpeningForm.Change.Error)
	}
	a.ChangeSent(sub.ID, nil)
	return sub.Changes[0]
}

func TestSettingTheOpeningBalanceAgainEditsTheReadOne(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenOpening("cash")
	if f := a.OpeningForm; f.Amount.Display() != "1,000" || f.Date != "2026-11-01" {
		t.Fatalf("表單 %+v，要讀到的 1,000 和 2026-11-01", f)
	}
	typeAmount(a.OpeningForm, "0−500=")
	want := rules.EditTransaction{TxID: rules.OpeningTxID("cash"), SeenVersion: 1, Entry: rules.OpeningBalance{
		Date: "2026-11-01", PaymentAccountID: "cash", Amount: -500_000,
	}}
	if got := savedOpening(t, a); !sameEntry(got, want) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestTheFirstOpeningBalanceIsANewTransaction(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenOpening("esun")
	typeAmount(a.OpeningForm, "2000")
	want := rules.NewTransaction{TxID: rules.OpeningTxID("esun"), CreatedAt: noon(), Entry: rules.OpeningBalance{
		Date: today, PaymentAccountID: "esun", Amount: 2_000_000,
	}}
	if got := savedOpening(t, a); !sameEntry(got, want) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestForeignOpeningBalanceHasAnOriginalAmountAndATWDCost(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenOpening("cash-jpy")
	typeOpening(a.OpeningForm, "10000", "2900")
	got := savedOpening(t, a).(rules.NewTransaction).Entry.(rules.OpeningBalance)
	if got.OrigAmount != 10_000_000 || got.Amount != 2_900_000 {
		t.Errorf("期初餘額 %+v，要 JPY 10,000 和台幣成本 2,900", got)
	}
}

func TestAnOpeningBalanceCannotBeSetBeforeItIsRead(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsRead(syncer.Accounts{PaymentAccounts: []rules.PaymentAccount{{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true}}}, nil)
	if a.OpenOpening("cash"); a.OpeningForm != nil {
		t.Error("沒有讀到期初餘額時打開了期初餘額表單")
	}
}

func TestOpeningBalanceCannotBeSetOffline(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenOpening("esun")
	typeAmount(a.OpeningForm, "2000")
	a.CameOnline(false)
	if _, ok := a.OpeningSave(noon()); ok || a.OpeningForm.Change.Error == "" {
		t.Errorf("離線時可以儲存期初餘額（%q）", a.OpeningForm.Change.Error)
	}
}

func TestAHomeCurrencyOpeningBalanceIsWhatTheCalculatorSettles(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	for text, want := range map[string]int64{"0−1500=": -1_500_000, "0−500+200=": -300_000, "2000": 2_000_000, "0": 0, "12.5": 12_500} {
		a.OpenOpening("esun")
		typeAmount(a.OpeningForm, text)
		if got := savedOpening(t, a).(rules.NewTransaction).Entry.(rules.OpeningBalance).Amount; got != want {
			t.Errorf("%q 存成 %d，要 %d", text, got, want)
		}
	}
	for _, text := range []string{"−", "5+"} {
		a.OpenOpening("esun")
		typeAmount(a.OpeningForm, text)
		if _, ok := a.OpeningSave(noon()); ok {
			t.Errorf("%q 可以儲存", text)
		}
	}
}

func TestAFailedAccountChangeKeepsTheFormOpenWithTheError(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenAccountForm("esun")
	sub, _ := a.AccountArchive(true)
	if a.AccountForm.Change.State != screen.ChangeSending {
		t.Fatalf("狀態 %v，要送出中", a.AccountForm.Change.State)
	}
	a.ChangeSent(sub.ID, &rules.InputError{Message: "已經有叫「玉山」的付款帳戶"})
	if a.AccountForm == nil {
		t.Fatal("送出失敗後，帳戶表單關閉了")
	}
	if c := a.AccountForm.Change; c.State != screen.ChangeFailed || c.Error != "已經有叫「玉山」的付款帳戶" {
		t.Errorf("送出失敗後 %+v", c)
	}
}

func TestAChangeSentAfterItsFormClosedStillRefreshesTheAccounts(t *testing.T) {
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	a.AccountsRead(s.ReadAccounts(t.Context()))
	a.AccountsCached(s.CachedAccounts())
	if a.Accounts.NeedsRead() {
		t.Fatal("顯示後帳戶頁仍要讀取")
	}
	a.OpenAccountForm("")
	a.AccountForm.Name = "郵局"
	sub, ok := a.AccountSave()
	a.CloseAccountForms()
	sendAccountChange(t, a, s, sub, ok)
	if !a.Accounts.NeedsRead() {
		t.Error("送出成功後，帳戶頁沒有重新讀取")
	}
}

func TestOnlyOneAccountChangeIsSentAtATime(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenAccountForm("esun")
	if _, ok := a.AccountArchive(true); !ok {
		t.Fatal("不能封存")
	}
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "800")
	if _, ok := a.CashCountSave(noon()); ok {
		t.Error("第 1 個修改還在送出中，第 2 個也送出了")
	}
}

func TestAnAmountTooLargeToKeepIsRejected(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenOpening("cash-jpy")
	typeOpening(a.OpeningForm, "999999999×999999999", "1")
	if _, ok := a.OpeningSave(noon()); ok {
		t.Error("超過範圍的原幣金額可以儲存")
	}
}

func TestANegativeForeignOpeningBalanceShowsWhyItIsRejected(t *testing.T) {
	const why = "不能是負數，因為換匯成本沒有負數的算法"
	a := accountsApp(t, fakeworker.New(t).URL)
	for _, amounts := range [][2]string{{"0−100=", "30"}, {"100", "0−30="}} {
		a.OpenOpening("cash-jpy")
		typeOpening(a.OpeningForm, amounts[0], amounts[1])
		if _, ok := a.OpeningSave(noon()); ok {
			t.Fatalf("%v 可以儲存", amounts)
		}
		if c := a.OpeningForm.Change; c.State != screen.ChangeFailed || !strings.HasSuffix(c.Error, why) {
			t.Errorf("%v 的說明 %+v", amounts, c)
		}
	}
}
