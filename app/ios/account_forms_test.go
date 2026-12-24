package main

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func accountSettings() rules.Settings {
	s := entrySettings()
	s.PaymentAccounts = append(s.PaymentAccounts,
		rules.PaymentAccount{ID: "old", Name: "舊帳戶", Kind: rules.AccountBank, Currency: "TWD", SortOrder: 4, Archived: true},
		rules.PaymentAccount{ID: "suica", Name: "Suica", Currency: "JPY", Kind: rules.AccountICCard, SortOrder: 6},
		rules.PaymentAccount{ID: "yuanta", Name: "元大證券", Currency: "TWD", Kind: rules.AccountInvestment, SettlementAccountID: "esun", SortOrder: 5})
	return s
}

func accountsShown(t *testing.T) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	useSettings(a, accountSettings())
	p := accountSettings().PaymentAccounts
	a.state.SetAccounts(view.AccountsData{
		CashAndBank: []view.AccountSummary{{Account: p[0], Balance: -500_000, OpeningDate: "2026-11-01"}, {Account: p[1]}},
		Foreign:     []view.AccountSummary{{Account: p[2], Balance: 50_000_000}},
		ICCard:      []view.AccountSummary{{Account: p[4], Balance: 2_000_000}},
		Investment:  []view.AccountSummary{{Account: p[5], Balance: 150_000_000}},
		Archived:    []view.AccountSummary{{Account: p[3]}},
	})
	return a, tester(a)
}

func disabled(t *testing.T, tt *appTester, names ...string) {
	t.Helper()
	for _, name := range names {
		if !access(t, tt, name).Disabled {
			t.Errorf("%q 沒有停用", name)
		}
	}
}

func TestAnAccountPageShowsItsBalanceAndActions(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "現金，$-500")
	wantTexts(t, tt, "餘額")
	lunch := rules.TransactionRow{ID: "lunch", Kind: rules.KindExpense, Date: "2026-11-11", Item: "小籠包", SubcategoryID: new("lunch"), AccountID: "cash",
		OrigCurrency: "TWD", OrigAmount: 180_000, AccountDelta: -180_000, SubcatAmount: 180_000}
	a.state.SetAccountDetail(view.AccountDetailData{Summary: view.AccountSummary{Account: accountSettings().PaymentAccounts[0], Balance: -500_000},
		MonthGroups: []view.AccountMonthGroup{{Month: "2026-11", MonthNet: -180_000, Transactions: []view.TransactionView{{Row: lunch}}}}})
	tt.Frame()
	wantTexts(t, tt, "餘額", "2026 年 11 月", "小籠包", "11/11 星期三")
	if _, ok := tt.Find("盤點"); !ok {
		t.Error("帳戶頁沒有盤點")
	}
	if _, ok := tt.Find("轉帳"); !ok {
		t.Error("帳戶頁沒有轉帳")
	}
}

func TestTheCountActionOpensTheCashCountSheet(t *testing.T) {
	_, tt := accountsShown(t)
	tap(t, tt, "玉山", "盤點")
	wantTexts(t, tt, "帳上餘額", "差額", "盤點日", "實際的餘額")
}

func TestTheTransferActionOpensTheEntryWithThisAccount(t *testing.T) {
	_, tt := accountsShown(t)
	tap(t, tt, "現金，$-500", "轉帳")
	if _, ok := tt.Find("記帳"); !ok {
		t.Error("按轉帳沒有打開記帳頁")
	}
}

func TestAnAccountIsArchivedAfterAConfirmation(t *testing.T) {
	_, tt := accountsShown(t)
	tap(t, tt, "玉山", "帳戶設定")
	wantTexts(t, tt, "帳戶設定", "種類", "銀行", "TWD 新台幣")
	tap(t, tt, "封存這個帳戶")
	tt.Frame()
	wantTexts(t, tt, "封存「玉山」？")
	click(t, tt, "封存")
	tt.Advance(settleTime)
	noTexts(t, tt, "帳戶設定", "盤點")
	wantTexts(t, tt, "現金和銀行")
}

func TestAnAccountPageThatFailsToReadOffersARetry(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "玉山")
	a.state.AccountDetailFailed(a.state.AccountPageID(), errors.New("disk I/O error"))
	tt.Frame()
	wantTexts(t, tt, "讀不到這個帳戶的交易", "重試")
}

func TestAnArchivedAccountCanBeUnarchived(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "已封存，1", "舊帳戶", "帳戶設定")
	before := len(jobs(a).jobs)
	tap(t, tt, "取消封存")
	tt.Frame()
	wantTexts(t, tt, "送出中")
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Errorf("取消封存送出 %d 個工作，要 1 個", n)
	}
}

func TestANewInvestmentAccountChoosesItsSettlementAccount(t *testing.T) {
	_, tt := accountsShown(t)
	click(t, tt, "新增付款帳戶")
	wantTexts(t, tt, "新增付款帳戶", "建立後不能改", "開帳日")
	click(t, tt, "名稱")
	tt.Type("富邦證券")
	tap(t, tt, "投資")
	wantTexts(t, tt, "投資帳戶只能用新台幣", "期初的成本")
	tap(t, tt, "交割帳戶 玉山")
	wantTexts(t, tt, "交割帳戶")
	tap(t, tt, "玉山")
	wantTexts(t, tt, "玉山")
	click(t, tt, "新增")
	tt.Frame()
	wantTexts(t, tt, "送出中")
}

func TestADuplicateNameIsMarked(t *testing.T) {
	_, tt := accountsShown(t)
	click(t, tt, "新增付款帳戶")
	click(t, tt, "名稱")
	tt.Type("玉山")
	tt.Frame()
	wantTexts(t, tt, "已有這個名稱")
	disabled(t, tt, "新增")
}

func TestASaleAboveTheCostShowsTheError(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "元大證券", "賣出")
	f := a.state.AccountsState.SellForm.Peek()
	a.state.SellCostRead(f.Trial(), 150_000_000, nil)
	tt.Frame()
	wantTexts(t, tt, "實收（存入 玉山）", "賣出日的成本 $150,000", "投資損益")
	for _, k := range "200000" {
		f.Press(screen.CalcKey(string(k)))
	}
	f.ChooseCost(true)
	for _, k := range "160000" {
		f.Press(screen.CalcKey(string(k)))
	}
	a.saveSale()
	tt.Frame()
	wantTexts(t, tt, "不能大於賣出日的成本 $150,000")
}

func countOpened(t *testing.T) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	actual, unrecorded := int64(900_000), rules.UnrecordedExpenseID
	tx := rules.TransactionRow{
		ID: "6e2a9c47-1f3b-4d8e-a5c2-9b7d0e4f1a36", Kind: rules.KindCashCount, Date: "2026-11-11", Item: "盤點",
		SubcategoryID: &unrecorded, AccountID: "cash", OrigCurrency: "TWD", OrigAmount: 100_000, AccountDelta: -100_000, SubcatAmount: 100_000,
		ActualAmount: &actual, CreatedAt: "2026-11-11T21:00:00Z", UpdatedAt: "2026-11-11T21:00:00Z",
	}
	a.state.ApplySettings(entrySettings(), rules.Uses{}, rules.MerchantTagUses{})
	a.state.SetHomeMonth(monthOf(tx))
	a.state.OpenTransaction(tx.ID)
	tt := tester(a)
	if _, ok := tt.Find("刪除這次盤點"); !ok {
		t.Fatal("點盤點沒有打開盤點表單")
	}
	return a, tt
}

func TestCancellingTheDeleteKeepsTheCashCount(t *testing.T) {
	a, tt := countOpened(t)
	before := len(jobs(a).jobs)
	tap(t, tt, "刪除這次盤點")
	tt.Frame()
	wantTexts(t, tt, "刪除這次盤點？")
	click(t, tt, "不刪除")
	tt.Frame()
	noTexts(t, tt, "刪除這次盤點？", "送出中")
	if n := len(jobs(a).jobs) - before; n != 0 {
		t.Fatalf("取消刪除後還送出 %d 個工作", n)
	}
	if _, ok := tt.Find("刪除這次盤點"); !ok {
		t.Error("取消刪除後，盤點表單不見了")
	}
}

func TestConfirmingTheDeleteSendsIt(t *testing.T) {
	a, tt := countOpened(t)
	before := len(jobs(a).jobs)
	tap(t, tt, "刪除這次盤點")
	tt.Frame()
	click(t, tt, "刪除")
	tt.Frame()
	wantTexts(t, tt, "送出中")
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Fatalf("確認刪除後送出 %d 個工作，要 1 個", n)
	}
}

func TestTheCashCountShowsWhyItsTrialFailed(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "現金（JPY），¥50,000", "盤點")
	f := a.state.AccountsState.CashCount.Peek()
	for _, k := range "0−100=" {
		f.Press(screen.CalcKey(string(k)))
	}
	a.state.CashCountTried(f.Trial(), screen.CashCountResult{}, &rules.InputError{Message: "外幣現金盤點的實際金額不能是負數"})
	tt.Frame()
	wantTexts(t, tt, "外幣現金盤點的實際金額不能是負數")
}

func TestAnICCardCanBeCountedAndToppedUp(t *testing.T) {
	_, tt := accountsShown(t)
	tap(t, tt, "Suica，¥2,000")
	if _, ok := tt.Find("加值"); !ok {
		t.Error("電子票證的帳戶頁沒有加值")
	}
	tap(t, tt, "盤點")
	wantTexts(t, tt, "帳上餘額", "實際的餘額（日圓）")
}

func TestTheAccountPageTitleFollowsARename(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "玉山")
	p := accountSettings().PaymentAccounts
	p[1].Name = "玉山 Richart"
	a.state.SetAccounts(view.AccountsData{CashAndBank: []view.AccountSummary{{Account: p[0]}, {Account: p[1]}}})
	tt.Frame()
	wantTexts(t, tt, "玉山 Richart")
}

func TestClosingTheOpeningSheetReturnsToTheSettings(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "玉山", "帳戶設定")
	a.state.OpenOpening("esun")
	tt.Frame()
	click(t, tt, "關閉")
	tt.Advance(settleTime)
	wantTexts(t, tt, "帳戶設定", "封存這個帳戶")
}

func TestAnOpeningDateAfterTheFirstTransactionIsMarked(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "玉山")
	lunch := rules.TransactionRow{ID: "lunch", Kind: rules.KindExpense, Date: "2026-11-05", Item: "午餐", SubcategoryID: new("lunch"), AccountID: "esun",
		OrigCurrency: "TWD", OrigAmount: 100_000, AccountDelta: -100_000, SubcatAmount: 100_000}
	a.state.SetAccountDetail(view.AccountDetailData{Summary: view.AccountSummary{Account: accountSettings().PaymentAccounts[1]},
		MonthGroups: []view.AccountMonthGroup{{Month: "2026-11", Transactions: []view.TransactionView{{Row: lunch}}}}})
	a.openOpening()
	tt.Frame()
	a.saveOpening()
	tt.Frame()
	wantTexts(t, tt, "第 1 筆交易在 11/5，開帳日不能比它晚")
	p := a.platform.(*fakePlatform)
	if n := len(p.haptics); n == 0 || p.haptics[n-1] != HapticError {
		t.Errorf("震動 %v，要錯誤震動", p.haptics)
	}
}
