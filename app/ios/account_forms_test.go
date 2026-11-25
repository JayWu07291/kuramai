package main

import (
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

func accountsShown(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	a.state.AccountsRead(syncer.Accounts{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, SortOrder: 1},
			{ID: "esun", Name: "玉山", Currency: "TWD", SortOrder: 2},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true, SortOrder: 3},
			{ID: "old", Name: "舊帳戶", Currency: "TWD", SortOrder: 4, Archived: true},
		},
		Balances: []syncer.AccountBalance{{PaymentAccountID: "cash", Amount: -500_000}},
		Openings: map[string]syncer.Opening{"cash": {Date: "2026-11-01", Amount: 1_000_000, Version: 1}},
	}, nil)
	return a, tester(a)
}

func disabled(t *testing.T, tt *ui.Tester, names ...string) {
	t.Helper()
	for _, name := range names {
		if !access(t, tt, name).Disabled {
			t.Errorf("%q 沒有停用", name)
		}
	}
}

func TestTheAccountsPageShowsEachAccountWithItsOpeningBalance(t *testing.T) {
	_, tt := accountsShown(t)
	wantTexts(t, tt, "現金", "TWD -500", "期初 TWD 1,000・2026-11-01", "玉山", "還沒設定期初餘額", "現金（JPY）", "已封存", "舊帳戶")
}

func TestANewAccountChoosesItsKindAndCurrency(t *testing.T) {
	a, tt := accountsShown(t)
	click(t, tt, "新增付款帳戶")
	wantTexts(t, tt, "幣別建立後不能修改")
	click(t, tt, "名稱")
	tt.Type("郵局")
	tap(t, tt, "JPY", "新增")
	f := a.state.AccountForm
	if f == nil || f.Name != "郵局" || f.Currency != "JPY" || f.Change.State != screen.ChangeSending {
		t.Fatalf("表單 %+v，要送出 JPY 的郵局", f)
	}
	tt.Frame()
	wantTexts(t, tt, "新增付款帳戶")
	disabled(t, tt, "新增")
}

func TestAccountSettingsLeadToTheOpeningBalanceAndTheCashCount(t *testing.T) {
	a, tt := accountsShown(t)
	click(t, tt, "現金")
	wantTexts(t, tt, "帳戶設定", "幣別 TWD", "封存這個帳戶")
	tap(t, tt, "設定期初餘額")
	if f := a.state.OpeningForm; f == nil || f.AccountID != "cash" || f.Amount.Display() != "1,000" {
		t.Fatalf("期初餘額表單 %+v", f)
	}
	wantTexts(t, tt, "開帳日")
	click(t, tt, "關閉")
	click(t, tt, "現金")
	tap(t, tt, "盤點現金")
	if f := a.state.CashCount; f == nil || f.AccountID != "cash" {
		t.Fatalf("盤點表單 %+v", f)
	}
	wantTexts(t, tt, "現金盤點", "帳上餘額", "差額", "盤點日")
}

func TestABankAccountHasNoCashCount(t *testing.T) {
	_, tt := accountsShown(t)
	click(t, tt, "玉山")
	noButtons(t, tt, "盤點現金")
}

func TestAnArchivedAccountCanBeUnarchived(t *testing.T) {
	a, tt := accountsShown(t)
	tap(t, tt, "舊帳戶", "取消封存")
	if f := a.state.AccountForm; f == nil || f.Change.State != screen.ChangeSending {
		t.Errorf("取消封存沒有送出：%+v", f)
	}
}

func TestOfflineDisablesTheAccountChanges(t *testing.T) {
	a, tt := accountsShown(t)
	a.state.CameOnline(false)
	tt.Frame()
	wantTexts(t, tt, "離線中：修改帳戶需要連線")
	disabled(t, tt, "新增付款帳戶")
	click(t, tt, "現金")
	disabled(t, tt, "儲存", "封存這個帳戶")
	_ = tt.Click("儲存")
	_ = tt.Click("封存這個帳戶")
	if c := a.state.AccountForm.Change; c.State != screen.ChangeEditing {
		t.Errorf("離線時按了停用的按鈕：%+v", c)
	}
	tap(t, tt, "盤點現金")
	disabled(t, tt, "OK")
}

func TestANegativeForeignOpeningBalanceShowsWhyItIsRejected(t *testing.T) {
	a, tt := accountsShown(t)
	click(t, tt, "現金（JPY）")
	tap(t, tt, "設定期初餘額")
	for _, k := range "0−100=" {
		a.state.OpeningForm.Press(screen.CalcKey(string(k)))
	}
	tap(t, tt, "台幣成本")
	a.state.OpeningForm.Press("3")
	tt.Frame()
	tap(t, tt, "OK")
	wantPrefix(t, tt, "沒有存成：外幣帳戶的期初原幣金額不能是負數")
	if a.state.OpeningForm == nil {
		t.Fatal("期初餘額表單關閉了")
	}
}

func countOpened(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := offlineApp(t)
	var body struct {
		Transactions []rules.StoredTransaction `json:"transactions"`
	}
	fakeworker.ReadExample(t, "account-transactions-200.json", &body)
	var id string
	for _, tx := range body.Transactions {
		if rules.Kind(tx.Kind) == rules.KindCashCount {
			id = tx.ID
		}
	}
	a.state.HomeRead("2026-11", syncer.Month{Transactions: body.Transactions, Settings: entrySettings()}, nil)
	a.state.OpenTransaction(id)
	if a.state.CashCount == nil {
		t.Fatal("點盤點沒有打開盤點表單")
	}
	return a, tester(a)
}

func TestCancellingTheDeleteKeepsTheCashCount(t *testing.T) {
	a, tt := countOpened(t)
	tap(t, tt, "刪除這次盤點")
	tt.Frame()
	wantTexts(t, tt, "刪除這次盤點？")
	click(t, tt, "不刪除")
	tt.Frame()
	noTexts(t, tt, "刪除這次盤點？")
	if f := a.state.CashCount; f == nil || f.Change.State != screen.ChangeEditing {
		t.Fatalf("取消刪除後，盤點 %+v", f)
	}
	if _, ok := tt.Find("刪除這次盤點"); !ok {
		t.Error("取消刪除後，盤點表單不見了")
	}
}

func TestConfirmingTheDeleteSendsIt(t *testing.T) {
	a, tt := countOpened(t)
	tap(t, tt, "刪除這次盤點")
	tt.Frame()
	click(t, tt, "刪除")
	if f := a.state.CashCount; f == nil || f.Change.State != screen.ChangeSending {
		t.Fatalf("確認刪除後，盤點 %+v", f)
	}
}

func TestAccountRowsGiveForeignDetails(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	a.state.Accounts.Loaded = true
	a.state.Accounts.Content = screen.Accounts{Active: []screen.AccountRow{
		{ID: "cash-jpy", Name: "現金（JPY）", Icon: "wallet", Balance: "TWD 14,125", Orig: "JPY 50,000", FxCost: "換匯成本 0.2825"},
	}}
	tt := tester(a)
	wantTexts(t, tt, "TWD 14,125", "JPY 50,000", "換匯成本 0.2825")
	if strings.Contains(strings.Join(tt.Texts(), ""), "還沒設定期初餘額") {
		t.Error("外幣帳戶的列顯示了期初餘額")
	}
}
