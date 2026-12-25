package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func pageSettings() rules.Settings {
	s := entrySettings()
	s.PaymentAccounts = append(s.PaymentAccounts,
		rules.PaymentAccount{ID: "suica", Name: "Suica", Currency: "JPY", Kind: rules.AccountICCard, SortOrder: 5},
		rules.PaymentAccount{ID: "yuanta", Name: "元大證券", Currency: "TWD", Kind: rules.AccountInvestment, SettlementAccountID: "esun", SortOrder: 6},
	)
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.InvestGainLossID, CategoryID: "other-income", Kind: rules.KindIncome, Name: "投資損益", Swatch: 10, IsSystem: true})
	return s
}

func pageData() view.AccountsData {
	d := sampleAccountsData()
	d.ICCard = []view.AccountSummary{{Account: pageSettings().PaymentAccounts[4], Balance: 2_000_000}}
	d.Investment = []view.AccountSummary{{Account: pageSettings().PaymentAccounts[5], Balance: 150_000_000}}
	return d
}

func pageApp(t *testing.T) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	useSettings(a, pageSettings())
	a.SetAccounts(pageData())
	return a
}

func cashDetail(t *testing.T) view.AccountDetailData {
	opening := stored(t, rules.OpeningTxID("cash"), rules.OpeningBalance{Date: "2026-10-01", PaymentAccountID: "cash", Amount: 1_000_000})
	lunch := rules.TransactionRow{ID: "lunch", Kind: rules.KindExpense, Date: "2026-11-11", Item: "小籠包", SubcategoryID: ptr("lunch"), AccountID: "cash",
		OrigCurrency: "TWD", OrigAmount: 180_000, AccountDelta: -180_000, SubcatAmount: 180_000}
	move := rules.TransactionRow{ID: "move", Kind: rules.KindTransfer, Date: "2026-11-10", AccountID: "cash", ToAccountID: ptr("esun"),
		OrigCurrency: "TWD", OrigAmount: 500_000, AccountDelta: -500_000, ToAccountDelta: ptr(int64(500_000))}
	count := rules.TransactionRow{ID: "count", Kind: rules.KindCashCount, Date: "2026-10-20", Item: "盤點", SubcategoryID: ptr(rules.UnrecordedExpenseID), AccountID: "cash",
		OrigCurrency: "TWD", OrigAmount: 20_000, AccountDelta: -20_000, SubcatAmount: 20_000, ActualAmount: ptr(int64(980_000))}
	return view.AccountDetailData{
		Summary:    pageData().CashAndBank[0],
		OpeningRow: &view.TransactionView{Row: opening},
		MonthGroups: []view.AccountMonthGroup{
			{Month: "2026-11", MonthNet: -680_000, Transactions: []view.TransactionView{{Row: lunch}, {Row: move}}},
			{Month: "2026-10", MonthNet: -20_000, Transactions: []view.TransactionView{{Row: count}}},
		},
	}
}

func TestAnAccountPageGroupsItsTransactionsByMonth(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.SetAccountDetail(cashDetail(t))
	p := a.AccountsState.AccountPage.Get()
	if p == nil || !p.Ready || p.Name != "現金" || p.Label != "餘額" || p.Big != "$0" {
		t.Fatalf("帳戶頁 %+v", p)
	}
	if len(p.Months) != 2 || p.Months[0].Head != "2026 年 11 月" || p.Months[0].Total.Text != "$-680" || p.Months[0].Total.Tone != screen.ToneExpense {
		t.Fatalf("月份 %+v", p.Months)
	}
	if r := p.Months[0].Rows[0]; r.Title != "小籠包" || r.Amount.Text != "$-180" || r.Detail != "11/11 星期三" || r.TxID != "lunch" {
		t.Errorf("支出列 %+v", r)
	}
	if r := p.Months[0].Rows[1]; r.Title != "轉帳" || r.Amount.Text != "$-500" || r.Detail != "11/10 星期二・→ 玉山" || !r.Transfer {
		t.Errorf("轉帳列 %+v", r)
	}
}

func TestTheOpeningBalanceIsItsOwnRowAtTheEndOfItsMonth(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.SetAccountDetail(cashDetail(t))
	rows := a.AccountsState.AccountPage.Get().Months[1].Rows
	last := rows[len(rows)-1]
	if !last.Opening || last.Title != "期初餘額" || last.Amount.Text != "$1,000" || last.Detail != "10/1 星期四" {
		t.Errorf("期初餘額列 %+v", last)
	}
	if a.AccountsState.AccountPage.Get().Months[1].Total.Text != "$-20" {
		t.Errorf("10 月的結餘 %+v，不含期初餘額", a.AccountsState.AccountPage.Get().Months[1].Total)
	}
}

func TestACashCountRowShowsTheActualAmountAndTheDifference(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.SetAccountDetail(cashDetail(t))
	r := a.AccountsState.AccountPage.Get().Months[1].Rows[0]
	if r.Title != "盤點" || r.Detail != "10/20 星期二・實際 $980" || r.Amount.Text != "$-20" || r.TxID != "count" {
		t.Errorf("盤點列 %+v", r)
	}
}

func TestAnAccountPageOffersTheActionsOfItsKind(t *testing.T) {
	a := pageApp(t)
	for id, want := range map[string][]string{
		"cash":     {"盤點", "轉帳"},
		"cash-jpy": {"盤點", "兌換"},
		"suica":    {"盤點", "加值"},
		"yuanta":   {"買進", "賣出"},
	} {
		a.OpenAccount(id)
		var got []string
		for _, x := range a.AccountsState.AccountPage.Get().Actions {
			got = append(got, x.Label())
		}
		if !sameEntry(got, want) {
			t.Errorf("%s 的動作 %v，要 %v", id, got, want)
		}
	}
}

func TestAnArchivedAccountPageHasNoActions(t *testing.T) {
	a := pageApp(t)
	d := pageData()
	old := rules.PaymentAccount{ID: "old", Name: "舊帳戶", Kind: rules.AccountBank, Currency: "TWD", Archived: true}
	d.Archived = []view.AccountSummary{{Account: old}}
	a.SetAccounts(d)
	a.OpenAccount("old")
	if p := a.AccountsState.AccountPage.Get(); len(p.Actions) != 0 || p.Small != "已封存" {
		t.Errorf("已封存的帳戶頁 %+v", p)
	}
}

func TestAnInvestmentPageShowsItsCostAndEachSalesGainOrLoss(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("yuanta")
	sale := rules.TransactionRow{ID: "sale", Kind: rules.KindTransfer, Date: "2026-11-05", Item: "賣出", SubcategoryID: ptr(rules.InvestGainLossID),
		AccountID: "yuanta", ToAccountID: ptr("esun"), OrigCurrency: "TWD", OrigAmount: 30_000_000, AccountDelta: -30_000_000,
		ToOrigCurrency: ptr("TWD"), ToOrigAmount: ptr(int64(32_000_000)), ToAccountDelta: ptr(int64(32_000_000)), SubcatAmount: 2_000_000}
	a.SetAccountDetail(view.AccountDetailData{Summary: pageData().Investment[0], MonthGroups: []view.AccountMonthGroup{
		{Month: "2026-11", MonthNet: -30_000_000, Transactions: []view.TransactionView{{Row: sale}}},
	}})
	p := a.AccountsState.AccountPage.Get()
	if p.Label != "投入的成本" || p.Small != "交割帳戶 玉山" || p.Months[0].Total.Tone != screen.ToneNone {
		t.Errorf("投資帳戶頁 %+v", p)
	}
	if r := p.Months[0].Rows[0]; r.Amount.Text != "$-30,000" || r.HomeNote != "投資損益 $2,000" || r.Detail != "11/5 星期四・→ 玉山" {
		t.Errorf("賣出列 %+v", r)
	}
}

func TestAForeignAccountPageShowsTodaysEstimateAndRate(t *testing.T) {
	a := pageApp(t)
	a.SetTodayRate("JPY", 0.2094)
	a.OpenAccount("cash-jpy")
	if got, want := a.AccountsState.AccountPage.Get().Small, "約 NT$10,261・今天的匯率 0.2094"; got != want {
		t.Errorf("外幣帳戶頁 %q，要 %q", got, want)
	}
}

func TestDetailOfAnotherAccountIsIgnored(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("esun")
	a.SetAccountDetail(cashDetail(t))
	if p := a.AccountsState.AccountPage.Get(); p.Name != "玉山" || p.Ready {
		t.Errorf("收到現金的明細後，玉山的帳戶頁 %+v", p)
	}
}

func TestClosingTheAccountPageForgetsIt(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.CloseAccount()
	if a.AccountsState.AccountPage.Get() != nil || a.AccountPageID() != "" {
		t.Errorf("關閉後帳戶頁 %+v", a.AccountsState.AccountPage.Get())
	}
}

func TestAccountActionsOpenATransferWithThisAccount(t *testing.T) {
	for _, c := range []struct {
		id       string
		action   screen.AccountAction
		from, to string
		item     string
	}{
		{"cash", screen.ActionTransfer, "cash", "esun", ""},
		{"cash-jpy", screen.ActionExchange, "cash", "cash-jpy", ""},
		{"suica", screen.ActionTopUp, "cash-jpy", "suica", "加值"},
		{"yuanta", screen.ActionBuy, "esun", "yuanta", "買進"},
	} {
		a := pageApp(t)
		a.OpenAccount(c.id)
		a.AccountAct(c.action)
		e := a.EntryState.Entry.Get()
		if e == nil || e.Kind.Get() != rules.KindTransfer || e.AccountID.Get() != c.from || e.ToAccountID.Get() != c.to || e.Item.Get() != c.item {
			t.Errorf("%s 的%s打開 %+v，要從 %s 到 %s、品項 %q", c.id, c.action.Label(), e, c.from, c.to, c.item)
		}
	}
}

func TestATopUpWithoutAnAccountOfTheCardsCurrencyLeavesTheSourceOpen(t *testing.T) {
	s := pageSettings()
	for i, p := range s.PaymentAccounts {
		if p.ID == "cash-jpy" {
			s.PaymentAccounts[i].Archived = true
		}
	}
	d := pageData()
	d.Foreign = nil
	a := newApp(screen.Preferences{})
	useSettings(a, s)
	a.SetAccounts(d)
	a.OpenAccount("suica")
	a.AccountAct(screen.ActionTopUp)
	if e := a.EntryState.Entry.Get(); e == nil || e.AccountID.Get() != "" || e.ToAccountID.Get() != "suica" || e.Item.Get() != "加值" {
		t.Errorf("沒有日圓帳戶時加值打開 %+v，轉出帳戶要留空讓人選", e)
	}
}

func TestTheCountActionOpensTheCashCount(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("esun")
	a.AccountAct(screen.ActionCount)
	if f := a.AccountsState.CashCount.Get(); f == nil || f.AccountID != "esun" {
		t.Errorf("盤點表單 %+v", f)
	}
}

func TestARowOnTheAccountPageOpensItsTransaction(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.SetAccountDetail(cashDetail(t))
	a.OpenTransaction("lunch")
	if e := a.EntryState.Entry.Get(); e == nil || !e.Editing() || e.TxID() != "lunch" {
		t.Fatalf("點小籠包打開 %+v", e)
	}
	a.CloseEntry()
	a.OpenTransaction("count")
	if f := a.AccountsState.CashCount.Get(); f == nil || !f.Editing() {
		t.Errorf("點盤點打開 %+v", f)
	}
}

func TestAFailedDetailReadShowsOnTheAccountPage(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	a.AccountDetailFailed("cash", errors.New("讀不到"))
	if p := a.AccountsState.AccountPage.Get(); p.Error != "讀不到" || p.Ready {
		t.Errorf("帳戶頁 %+v", p)
	}
}

func TestAccountPageUsesDetailSummaryOverStaleAccountsData(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	d := cashDetail(t)
	d.Summary.Balance = -680_000
	a.SetAccountDetail(d)

	p := a.AccountsState.AccountPage.Get()
	if p == nil || !p.Ready || p.Big != "$-680" {
		t.Fatalf("帳戶頁應使用詳細資料的餘額，實際 %+v", p)
	}
	if got := a.AccountsState.Accounts.Get().Groups[0].Rows[0].Amount; got != "$0" {
		t.Errorf("帳戶列表餘額不應被單一帳戶讀取改寫，實際 %q，要 %q", got, "$0")
	}
}

func TestFailedDetailOfAnotherAccountIsIgnored(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("esun")
	a.AccountDetailFailed("cash", errors.New("舊帳戶失敗"))
	if p := a.AccountsState.AccountPage.Get(); p == nil || p.Name != "玉山" || p.Error != "" {
		t.Errorf("舊帳戶錯誤不得蓋掉目前帳戶，實際 %+v", p)
	}
}
