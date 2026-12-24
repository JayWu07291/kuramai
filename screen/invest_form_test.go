package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func sellOpened(t *testing.T) *screen.App {
	t.Helper()
	a := pageApp(t)
	a.OpenAccount("yuanta")
	a.AccountAct(screen.ActionSell)
	if a.AccountsState.SellForm.Get() == nil {
		t.Fatal("賣出沒有打開表單")
	}
	return a
}

func costKnown(t *testing.T, a *screen.App, cost int64) {
	t.Helper()
	trial, ok := a.SellCostWanted()
	if !ok {
		t.Fatal("沒有要讀的賣出日成本")
	}
	a.SellCostRead(trial, cost, nil)
}

func typeSale(a *screen.App, proceeds, cost string) {
	f := a.AccountsState.SellForm.Get()
	f.ChooseCost(false)
	typeAmount(f, proceeds)
	f.ChooseCost(true)
	typeAmount(f, cost)
}

func TestASaleRecordsProceedsAndCostAsOneTransfer(t *testing.T) {
	a := sellOpened(t)
	f := a.AccountsState.SellForm.Get()
	if f.AccountID != "yuanta" || f.SettlementName != "玉山" || f.Date.Get() != today {
		t.Fatalf("賣出表單 %+v", f)
	}
	costKnown(t, a, 150_000_000)
	typeSale(a, "32000", "30000")
	if got := f.GainLoss(); got != "$2,000" {
		t.Errorf("投資損益 %q，要 $2,000", got)
	}
	sub, ok := a.SellSave(noon())
	if !ok {
		t.Fatalf("不能儲存：%+v", f)
	}
	want := rules.Transfer{Date: today, Item: "賣出", FromAccountID: "yuanta", ToAccountID: "esun", Amount: 30_000_000, ToAmount: 32_000_000}
	got, isNew := sub.Changes[0].(rules.NewTransaction)
	if !isNew || !sameEntry(got.Entry, want) {
		t.Errorf("送出 %+v，要 %+v", sub.Changes[0], want)
	}
}

func TestTheCostHintShowsTheCostOnTheSaleDate(t *testing.T) {
	a := sellOpened(t)
	if text, bad := a.AccountsState.SellForm.Get().CostHint(); text != "" || bad {
		t.Errorf("還沒讀到成本時 %q %v", text, bad)
	}
	costKnown(t, a, 150_000_000)
	if text, bad := a.AccountsState.SellForm.Get().CostHint(); text != "賣出日的成本 $150,000" || bad {
		t.Errorf("讀到成本後 %q %v", text, bad)
	}
}

func TestACostAboveTheCostOnTheSaleDateIsRejected(t *testing.T) {
	a := sellOpened(t)
	costKnown(t, a, 150_000_000)
	typeSale(a, "200000", "150001")
	if _, ok := a.SellSave(noon()); ok {
		t.Fatal("賣掉的成本大於賣出日的成本，還是可以儲存")
	}
	if text, bad := a.AccountsState.SellForm.Get().CostHint(); text != "不能大於賣出日的成本 $150,000" || !bad {
		t.Errorf("提示 %q %v", text, bad)
	}
	if got := a.AccountsState.SellForm.Get().GainLoss(); got != screen.Unknown {
		t.Errorf("成本超過時，投資損益 %q", got)
	}
}

func TestANegativeCostIsRejected(t *testing.T) {
	a := sellOpened(t)
	costKnown(t, a, 150_000_000)
	typeSale(a, "100", "0−5=")
	if _, ok := a.SellSave(noon()); ok {
		t.Fatal("負的成本可以儲存")
	}
	if text, bad := a.AccountsState.SellForm.Get().CostHint(); text != "成本不能是負數" || !bad {
		t.Errorf("提示 %q %v", text, bad)
	}
}

func TestNegativeProceedsAreRejected(t *testing.T) {
	a := sellOpened(t)
	costKnown(t, a, 150_000_000)
	typeSale(a, "0−5=", "100")
	if _, ok := a.SellSave(noon()); ok {
		t.Fatal("負的實收可以儲存")
	}
	if got := a.AccountsState.SellForm.Get().ProceedsProblem(); got != "實收金額不能是負數" {
		t.Errorf("實收的提示 %q", got)
	}
}

func TestZeroCostAndZeroProceedsCanBeSaved(t *testing.T) {
	a := sellOpened(t)
	costKnown(t, a, 150_000_000)
	typeSale(a, "0", "0")
	if _, ok := a.SellSave(noon()); !ok {
		t.Errorf("成本 0、實收 0 不能儲存：%+v", a.AccountsState.SellForm.Get())
	}
}

func TestSavingWithOnlyTheProceedsMovesToTheCost(t *testing.T) {
	a := sellOpened(t)
	costKnown(t, a, 150_000_000)
	typeAmount(a.AccountsState.SellForm.Get(), "500")
	if _, ok := a.SellSave(noon()); ok {
		t.Fatal("還沒輸入成本就儲存了")
	}
	if !a.AccountsState.SellForm.Get().CostActive.Get() {
		t.Error("只輸入實收後按 OK，沒有換到成本")
	}
}

func TestASaleWaitsForTheCostOfItsDate(t *testing.T) {
	a := sellOpened(t)
	typeSale(a, "100", "100")
	if _, ok := a.SellSave(noon()); ok {
		t.Error("還沒讀到賣出日的成本就儲存了")
	}
}

func TestEditingASaleExcludesItFromTheCostOfItsDate(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("yuanta")
	sale := rules.TransactionRow{ID: "sale", Kind: rules.KindTransfer, Date: "2026-11-05", Item: "賣出", SubcategoryID: ptr(rules.InvestGainLossID),
		AccountID: "yuanta", ToAccountID: ptr("esun"), OrigCurrency: "TWD", OrigAmount: 30_000_000, AccountDelta: -30_000_000,
		ToOrigCurrency: ptr("TWD"), ToOrigAmount: ptr(int64(32_000_000)), ToAccountDelta: ptr(int64(32_000_000)), SubcatAmount: 2_000_000}
	a.SetAccountDetail(view.AccountDetailData{Summary: pageData().Investment[0], MonthGroups: []view.AccountMonthGroup{
		{Month: "2026-11", Transactions: []view.TransactionView{{Row: sale}}},
	}})
	a.OpenTransaction("sale")
	f := a.AccountsState.SellForm.Get()
	if f == nil || !f.Editing() || f.Date.Get() != "2026-11-05" || f.Proceeds.Display() != "32,000" || f.Cost.Display() != "30,000" {
		t.Fatalf("修改賣出 %+v", f)
	}
	trial, ok := a.SellCostWanted()
	if !ok || trial.TxID != "sale" || trial.Date != "2026-11-05" {
		t.Fatalf("要讀的成本 %+v", trial)
	}
	a.SellCostRead(trial, 150_000_000, nil)
	sub, ok := a.SellSave(noon())
	if _, edit := sub.Changes[0].(rules.EditTransaction); !ok || !edit {
		t.Errorf("修改賣出送出 %+v", sub)
	}
}

func TestEditingASaleKeepsItsItemNoteAndTags(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("yuanta")
	note := "台積電"
	sale := rules.TransactionRow{ID: "sale", Kind: rules.KindTransfer, Date: "2026-11-05", Item: "賣台積電", Note: &note, TagIDs: []string{"trip"}, SubcategoryID: ptr(rules.InvestGainLossID),
		AccountID: "yuanta", ToAccountID: ptr("esun"), OrigCurrency: "TWD", OrigAmount: 30_000_000, AccountDelta: -30_000_000,
		ToOrigCurrency: ptr("TWD"), ToOrigAmount: ptr(int64(32_000_000)), ToAccountDelta: ptr(int64(32_000_000)), SubcatAmount: 2_000_000}
	a.SetAccountDetail(view.AccountDetailData{Summary: pageData().Investment[0], MonthGroups: []view.AccountMonthGroup{
		{Month: "2026-11", Transactions: []view.TransactionView{{Row: sale}}},
	}})
	a.OpenTransaction("sale")
	trial, _ := a.SellCostWanted()
	a.SellCostRead(trial, 150_000_000, nil)
	sub, ok := a.SellSave(noon())
	if !ok {
		t.Fatal("不能儲存")
	}
	got := sub.Changes[0].(rules.EditTransaction).Entry.(rules.Transfer)
	if got.Item != "賣台積電" || got.Note != "台積電" || !sameEntry(got.TagIDs, []string{"trip"}) {
		t.Errorf("修改後 %+v，要保留品項、備註和標籤", got)
	}
}

func TestACostBeingReadIsNotAskedForAgain(t *testing.T) {
	a := sellOpened(t)
	if _, ok := a.SellCostWanted(); !ok {
		t.Fatal("沒有要讀的成本")
	}
	if _, again := a.SellCostWanted(); again {
		t.Error("還在讀的成本又要讀一次")
	}
}
