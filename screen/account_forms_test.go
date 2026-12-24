package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func savedAccount(t *testing.T, a *screen.App) rules.PaymentAccount {
	t.Helper()
	sub, ok := a.AccountSave(noon())
	if !ok {
		t.Fatalf("不能儲存帳戶：%s", a.AccountsState.AccountForm.Get().Change.Get().Error)
	}
	a.ChangeSent(sub.ID, nil)
	return sub.Changes[0].(rules.SavePaymentAccount).Account
}

func TestANewAccountCanBeOfFourKinds(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("")
	var got []string
	for _, k := range a.AccountsState.AccountForm.Get().Kinds() {
		got = append(got, screen.KindName(k))
	}
	if want := []string{"現金", "銀行", "電子票證", "投資"}; !sameEntry(got, want) {
		t.Errorf("種類 %v，要 %v", got, want)
	}
}

func TestANewInvestmentAccountIsInTWDWithAHomeBankForSettlement(t *testing.T) {
	a := pageApp(t)
	a.OpenAccountForm("")
	f := a.AccountsState.AccountForm.Get()
	f.Name.Set("富邦證券")
	f.ChooseCurrency("JPY")
	f.ChooseKind(rules.AccountInvestment)
	if f.Currency.Get() != "TWD" || !sameEntry(f.Currencies(), []string{"TWD"}) {
		t.Errorf("投資帳戶的幣別 %s，可選 %v，要只有 TWD", f.Currency.Get(), f.Currencies())
	}
	if got := names(f.SettlementChoices()); !sameEntry(got, []string{"玉山"}) {
		t.Errorf("交割帳戶可選 %v，要只有沒封存的台幣銀行帳戶", got)
	}
	if got := savedAccount(t, a); got.SettlementAccountID != "esun" || got.Kind != rules.AccountInvestment || got.Currency != "TWD" {
		t.Errorf("儲存的投資帳戶 %+v", got)
	}
}

func TestAnInvestmentAccountNeedsAHomeBankAccount(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(summaries(rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash}))
	a.OpenAccountForm("")
	a.AccountsState.AccountForm.Get().Name.Set("富邦證券")
	a.AccountsState.AccountForm.Get().ChooseKind(rules.AccountInvestment)
	if _, ok := a.AccountSave(noon()); ok {
		t.Fatal("沒有交割帳戶的投資帳戶可以儲存")
	}
	if got := a.AccountsState.AccountForm.Get().Change.Get().Error; got != "要先有沒有封存的台幣銀行帳戶，才能當交割帳戶" {
		t.Errorf("錯誤 %q", got)
	}
}

func TestANewAccountSavesItsOpeningBalanceWithIt(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("")
	f := a.AccountsState.AccountForm.Get()
	f.Name.Set("郵局")
	typeAmount(f, "2000")
	f.OpeningDate.Set("2026-11-01")
	sub, ok := a.AccountSave(noon())
	if !ok || len(sub.Changes) != 2 {
		t.Fatalf("送出 %+v，要帳戶和期初餘額 2 個修改", sub)
	}
	id := sub.Changes[0].(rules.SavePaymentAccount).Account.ID
	want := rules.NewTransaction{TxID: rules.OpeningTxID(id), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: id, Amount: 2_000_000}}
	got, isNew := sub.Changes[1].(rules.NewTransaction)
	if !isNew || got.TxID != want.TxID || !sameEntry(got.Entry, want.Entry) {
		t.Errorf("期初餘額 %+v，要 %+v", sub.Changes[1], want)
	}
}

func TestANewAccountOpensTodayWithNothingByDefault(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("")
	if f := a.AccountsState.AccountForm.Get(); f.OpeningDate.Get() != today || f.Opening.Display() != "0" {
		t.Errorf("新帳戶 開帳日 %s、期初餘額 %s，要今天和 0", f.OpeningDate.Get(), f.Opening.Display())
	}
}

func TestAnAccountNameAlreadyUsedIsRejected(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("")
	a.AccountsState.AccountForm.Get().Name.Set("玉山 ")
	if !a.AccountsState.AccountForm.Get().NameTaken() {
		t.Error("「玉山」已經有了，沒有提示")
	}
	if _, ok := a.AccountSave(noon()); ok {
		t.Error("重複的名稱可以儲存")
	}
	a.OpenAccountForm("esun")
	if a.AccountsState.AccountForm.Get().NameTaken() {
		t.Error("帳戶自己的名稱被當成重複")
	}
}

func TestAccountSettingsShowWhatCannotChange(t *testing.T) {
	a := pageApp(t)
	opening := stored(t, rules.OpeningTxID("cash"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1_000_000})
	a.OpenAccount("cash")
	a.SetAccountDetail(view.AccountDetailData{Summary: pageData().CashAndBank[0], OpeningRow: &view.TransactionView{Row: opening}})
	a.OpenAccountForm("cash")
	f := a.AccountsState.AccountForm.Get()
	if f.KindName() != "現金" || f.OpeningText.Get() != "$1,000・2026/11/01" || f.SettlementName.Get() != "" {
		t.Errorf("帳戶設定 %+v", f)
	}
	if f.CanSave() {
		t.Error("名稱沒改也可以儲存")
	}
	f.Name.Set("零錢")
	if !f.CanSave() {
		t.Error("改了名稱不能儲存")
	}
	a.OpenAccountForm("yuanta")
	if got := a.AccountsState.AccountForm.Get().SettlementName.Get(); got != "玉山" {
		t.Errorf("投資帳戶的交割帳戶 %q", got)
	}
}

func TestAnAccountsCurrencyCannotChangeAfterItIsCreated(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("cash-jpy")
	a.AccountsState.AccountForm.Get().ChooseCurrency("TWD")
	if got := a.AccountsState.AccountForm.Get().Currencies(); len(got) != 1 || got[0] != "JPY" {
		t.Errorf("可選的幣別 %v，要只有 JPY", got)
	}
	if got := savedAccount(t, a); got.Currency != "JPY" {
		t.Errorf("儲存的幣別 %s，要 JPY", got.Currency)
	}
}

func TestANewAccountChoosesItsCurrency(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("")
	a.AccountsState.AccountForm.Get().Name.Set("美元帳戶")
	a.AccountsState.AccountForm.Get().ChooseCurrency("USD")
	if got := savedAccount(t, a); got.Currency != "USD" || got.Name != "美元帳戶" {
		t.Errorf("儲存的帳戶 %+v，要美元帳戶", got)
	}
}

func TestANewAccountHasTheDefaultIconOfItsKind(t *testing.T) {
	a := accountsApp(t)
	for kind, want := range map[rules.AccountKind]string{rules.AccountCash: "wallet", rules.AccountBank: "landmark", rules.AccountICCard: "wallet"} {
		a.OpenAccountForm("")
		a.AccountsState.AccountForm.Get().Name.Set("新帳戶")
		a.AccountsState.AccountForm.Get().ChooseKind(kind)
		if got := savedAccount(t, a); got.Icon != want || got.Kind != kind {
			t.Errorf("%s 的圖示 %q，要 %q", kind, got.Icon, want)
		}
	}
}

func TestANewAccountComesLast(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("")
	a.AccountsState.AccountForm.Get().Name.Set("郵局")
	if got := savedAccount(t, a); got.SortOrder != 4 {
		t.Errorf("順序 %d，要排在順序 3 的帳戶之後（4）", got.SortOrder)
	}
}

func TestAccountChangesWorkOffline(t *testing.T) {
	a := accountsApp(t)
	a.CameOnline(false)
	if !a.CanChangeAccounts() {
		t.Error("離線時應可修改本機帳戶")
	}
	a.OpenAccountForm("esun")
	if sub, ok := a.AccountSave(noon()); !ok {
		t.Errorf("離線時不能儲存帳戶：%s", a.AccountsState.AccountForm.Get().Change.Get().Error)
	} else {
		a.ChangeSent(sub.ID, nil)
	}
}

func savedOpening(t *testing.T, a *screen.App) rules.Change {
	t.Helper()
	sub, ok := a.OpeningSave(noon())
	if !ok {
		t.Fatalf("不能儲存期初餘額：%s", a.AccountsState.OpeningForm.Get().Change.Get().Error)
	}
	a.ChangeSent(sub.ID, nil)
	return sub.Changes[0]
}

func TestSettingTheOpeningBalanceAgainEditsTheReadOne(t *testing.T) {
	a := accountsApp(t)
	opening := stored(t, rules.OpeningTxID("cash"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1_000_000})
	a.SetAccountDetail(view.AccountDetailData{Summary: sampleAccountsData().CashAndBank[0], OpeningRow: &view.TransactionView{Row: opening}})
	a.OpenOpening("cash")
	if f := a.AccountsState.OpeningForm.Get(); f.Amount.Display() != "1,000" || f.Date.Get() != "2026-11-01" {
		t.Fatalf("表單 %+v，要讀到的 1,000 和 2026-11-01", f)
	}
	typeAmount(a.AccountsState.OpeningForm.Get(), "0−500=")
	want := rules.EditTransaction{TxID: rules.OpeningTxID("cash"), Entry: rules.OpeningBalance{
		Date: "2026-11-01", PaymentAccountID: "cash", Amount: -500_000,
	}}
	if got := savedOpening(t, a); !sameEntry(got, want) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestTheFirstOpeningBalanceIsANewTransaction(t *testing.T) {
	a := accountsApp(t)
	a.OpenOpening("esun")
	typeAmount(a.AccountsState.OpeningForm.Get(), "2000")
	want := rules.NewTransaction{TxID: rules.OpeningTxID("esun"), CreatedAt: noon(), Entry: rules.OpeningBalance{
		Date: today, PaymentAccountID: "esun", Amount: 2_000_000,
	}}
	if got := savedOpening(t, a); !sameEntry(got, want) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestAnOpeningBalanceCannotBeSetBeforeTheAccountsArrive(t *testing.T) {
	a := newApp(screen.Preferences{})
	if a.OpenOpening("cash"); a.AccountsState.OpeningForm.Get() != nil {
		t.Error("還沒收到帳戶時打開了期初餘額表單")
	}
}

func TestAHomeCurrencyOpeningBalanceIsWhatTheCalculatorSettles(t *testing.T) {
	a := accountsApp(t)
	for text, want := range map[string]int64{"0−1500=": -1_500_000, "0−500+200=": -300_000, "2000": 2_000_000, "0": 0, "12.5": 12_500} {
		a.OpenOpening("esun")
		typeAmount(a.AccountsState.OpeningForm.Get(), text)
		if got := savedOpening(t, a).(rules.NewTransaction).Entry.(rules.OpeningBalance).Amount; got != want {
			t.Errorf("%q 存成 %d，要 %d", text, got, want)
		}
	}
	for _, text := range []string{"−", "5+"} {
		a.OpenOpening("esun")
		typeAmount(a.AccountsState.OpeningForm.Get(), text)
		if _, ok := a.OpeningSave(noon()); ok {
			t.Errorf("%q 可以儲存", text)
		}
	}
}

func TestAFailedAccountChangeKeepsTheFormOpenWithTheError(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("esun")
	sub, _ := a.AccountArchive(true)
	if a.AccountsState.AccountForm.Get().Change.Get().State != screen.ChangeSending {
		t.Fatalf("狀態 %v，要送出中", a.AccountsState.AccountForm.Get().Change.Get().State)
	}
	a.ChangeSent(sub.ID, &rules.InputError{Message: "已經有叫「玉山」的付款帳戶"})
	if a.AccountsState.AccountForm.Get() == nil {
		t.Fatal("送出失敗後，帳戶表單關閉了")
	}
	if c := a.AccountsState.AccountForm.Get().Change.Get(); c.State != screen.ChangeFailed || c.Error != "已經有叫「玉山」的付款帳戶" {
		t.Errorf("送出失敗後 %+v", c)
	}
}

func TestOnlyOneAccountChangeIsSentAtATime(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("esun")
	if _, ok := a.AccountArchive(true); !ok {
		t.Fatal("不能封存")
	}
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "800")
	if _, ok := a.CashCountSave(noon()); ok {
		t.Error("第 1 個修改還在送出中，第 2 個也送出了")
	}
}

func TestAnAmountTooLargeToKeepIsRejected(t *testing.T) {
	a := accountsApp(t)
	a.OpenOpening("cash-jpy")
	typeAmount(a.AccountsState.OpeningForm.Get(), "999999999×999999999")
	if _, ok := a.OpeningSave(noon()); ok {
		t.Error("超過範圍的原幣金額可以儲存")
	}
}

func TestUnarchivingAnInvestmentNeedsItsSettlementAccountUnarchived(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(summaries(
		rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash},
		rules.PaymentAccount{ID: "esun", Name: "玉山", Currency: "TWD", Kind: rules.AccountBank, Archived: true},
		rules.PaymentAccount{ID: "yuanta", Name: "元大證券", Currency: "TWD", Kind: rules.AccountInvestment, SettlementAccountID: "esun", Archived: true},
	))
	a.OpenAccountForm("yuanta")
	if _, ok := a.AccountArchive(false); ok {
		t.Fatal("交割帳戶封存了，投資帳戶還是取消封存")
	}
	if got := a.AccountsState.AccountForm.Get().Change.Get().Error; got != "交割帳戶「玉山」已封存，要先取消封存它" {
		t.Errorf("錯誤 %q", got)
	}
}

func TestSwitchingBackFromInvestmentDropsTheSettlementAccount(t *testing.T) {
	a := pageApp(t)
	a.OpenAccountForm("")
	a.AccountsState.AccountForm.Get().Name.Set("零錢")
	a.AccountsState.AccountForm.Get().ChooseKind(rules.AccountInvestment)
	a.AccountsState.AccountForm.Get().ChooseKind(rules.AccountCash)
	if got := savedAccount(t, a); got.SettlementAccountID != "" {
		t.Errorf("現金帳戶帶了交割帳戶 %q", got.SettlementAccountID)
	}
}

func TestARecordedOpeningBalanceWaitsForItsAmount(t *testing.T) {
	a := accountsApp(t)
	if a.OpenOpening("cash"); a.AccountsState.OpeningForm.Get() != nil {
		t.Error("還沒讀到期初餘額的金額就打開了表單，儲存時會變成 0")
	}
}

func TestTheOpeningSheetKeepsTheAccountSettingsUnderIt(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("esun")
	a.AccountsState.AccountForm.Get().Name.Set("玉山 Richart")
	a.OpenOpening("esun")
	a.CloseAccountSheets()
	if f := a.AccountsState.AccountForm.Get(); f == nil || f.Name.Get() != "玉山 Richart" {
		t.Errorf("關掉期初餘額後，帳戶設定 %+v", f)
	}
	if a.AccountsState.OpeningForm.Get() != nil {
		t.Error("期初餘額沒有關掉")
	}
}

func TestTheOpeningLabelFollowsTheAccountKind(t *testing.T) {
	if got := screen.OpeningLabel(rules.AccountInvestment); got != "期初的成本" {
		t.Errorf("投資帳戶 %q", got)
	}
	if got := screen.OpeningLabel(rules.AccountBank); got != "期初餘額" {
		t.Errorf("銀行帳戶 %q", got)
	}
}

func cashWithLunch(t *testing.T) view.AccountDetailData {
	opening := stored(t, rules.OpeningTxID("cash"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1_000_000})
	lunch := rules.TransactionRow{ID: "lunch", Kind: rules.KindExpense, Date: "2026-11-05", Item: "午餐", SubcategoryID: ptr("lunch"), AccountID: "cash",
		OrigCurrency: "TWD", OrigAmount: 100_000, AccountDelta: -100_000, SubcatAmount: 100_000}
	return view.AccountDetailData{Summary: pageData().CashAndBank[0], OpeningRow: &view.TransactionView{Row: opening},
		MonthGroups: []view.AccountMonthGroup{{Month: "2026-11", Transactions: []view.TransactionView{{Row: lunch}}}}}
}

func TestTheSettingsShowTheOpeningBalanceJustSaved(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.SetAccountDetail(cashWithLunch(t))
	a.OpenAccountForm("cash")
	d := cashWithLunch(t)
	d.OpeningRow.Row = stored(t, rules.OpeningTxID("cash"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 2_000_000})
	a.SetAccountDetail(d)
	if got := a.AccountsState.AccountForm.Get().OpeningText.Get(); got != "$2,000・2026/11/01" {
		t.Errorf("存了期初餘額以後，設定顯示 %q", got)
	}
}

func TestAnOpeningDateAfterTheFirstTransactionIsRefused(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.SetAccountDetail(cashWithLunch(t))
	a.OpenOpening("cash")
	a.AccountsState.OpeningForm.Get().Date.Set("2026-11-06")
	if _, ok := a.OpeningSave(noon()); ok {
		t.Fatal("開帳日比第 1 筆交易晚，還是送出了")
	}
	if got := a.AccountsState.OpeningForm.Get().DateProblem(); got != "第 1 筆交易在 11/5，開帳日不能比它晚" {
		t.Errorf("提示 %q", got)
	}
	a.AccountsState.OpeningForm.Get().Date.Set("2026-11-05")
	if got := a.AccountsState.OpeningForm.Get().DateProblem(); got != "" {
		t.Errorf("開帳日和第 1 筆交易同一天，提示 %q", got)
	}
}
