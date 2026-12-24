package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func readingApplyFixture(t *testing.T) (screen.App, rules.Settings, rules.Settings, rules.TransactionRow, view.AccountsData, view.AccountDetailData, *screen.RecurringForm) {
	t.Helper()
	st := screen.New(true, "2026-11-12", screen.Preferences{}, screen.DefaultThemeStore())
	base := entrySettings()
	rule := rules.RecurringRule{
		ID:             "rent",
		Kind:           rules.KindExpense,
		SubcategoryID:  "misc",
		AccountID:      "esun",
		PaymentMethod:  rules.MethodRemit,
		Item:           "房租",
		Amount:         15_000_000,
		Currency:       "TWD",
		Freq:           rules.FreqMonthly,
		Interval:       1,
		MonthDays:      []int{5},
		StartDate:      "2026-01-05",
		EndKind:        rules.EndNever,
		LastGenerated:  "2026-11-05",
		GeneratedCount: 11,
	}
	base.RecurringRules = []rules.RecurringRule{rule}
	merchant := "bakery"
	lunch := "lunch"
	tx := rules.TransactionRow{
		ID:            "tx-1",
		Kind:          rules.KindExpense,
		Date:          "2026-11-12",
		Item:          "小籠包",
		SubcategoryID: &lunch,
		MerchantID:    &merchant,
		AccountID:     "cash",
		OrigCurrency:  "TWD",
		OrigAmount:    180_000,
		AccountDelta:  -180_000,
		SubcatAmount:  180_000,
		CreatedAt:     "2026-11-12T04:00:00Z",
		UpdatedAt:     "2026-11-12T04:00:00Z",
	}
	initialHome := view.HomeMonthData{
		Month: "2026-11",
		Days:  []view.DayGroup{{Date: "2026-11-12", Transactions: []view.TransactionView{{Row: tx}}}},
	}
	accounts := view.AccountsData{
		CashAndBank: []view.AccountSummary{{Account: base.PaymentAccounts[0], Balance: 500_000}},
	}
	detail := view.AccountDetailData{
		Summary: accounts.CashAndBank[0],
		MonthGroups: []view.AccountMonthGroup{
			{Month: "2026-11", MonthNet: -180_000, Transactions: []view.TransactionView{{Row: tx}}},
		},
	}

	st.ApplySettings(base, rules.Uses{}, rules.MerchantTagUses{})
	st.SetAccounts(accounts)
	st.OpenAccount("cash")
	st.SetAccountDetail(detail)
	st.SetHomeMonth(initialHome)
	st.OpenEntry("2026-11-12")
	st.EditRecurring("rent")
	form := st.RecurringState.RecurringForm.Peek()
	form.ToggleMonthDay(10)
	if form.PastCount() != 1 {
		t.Fatalf("前置條件：PastCount = %d，要 1", form.PastCount())
	}

	updated := base
	updated.Subcategories = append([]rules.Subcategory(nil), base.Subcategories...)
	for i := range updated.Subcategories {
		if updated.Subcategories[i].ID == "lunch" {
			updated.Subcategories[i].Name = "早午餐"
			updated.Subcategories[i].Swatch = 4
		}
	}
	updated.Merchants = append([]rules.Merchant(nil), base.Merchants...)
	for i := range updated.Merchants {
		if updated.Merchants[i].ID == "bakery" {
			updated.Merchants[i].Name = "麵包店二店"
		}
	}
	updated.Tags = append([]rules.Tag(nil), base.Tags...)
	updated.Tags = append(updated.Tags, rules.Tag{ID: "camp", Name: "露營"})
	moved := rule
	moved.LastGenerated = "2026-11-10"
	moved.GeneratedCount = 12
	updated.RecurringRules = []rules.RecurringRule{moved}

	newAccounts := view.AccountsData{
		CashAndBank: []view.AccountSummary{{Account: updated.PaymentAccounts[0], Balance: 750_000}},
	}
	newDetail := view.AccountDetailData{
		Summary: newAccounts.CashAndBank[0],
		MonthGroups: []view.AccountMonthGroup{
			{Month: "2026-11", MonthNet: -180_000, Transactions: []view.TransactionView{{Row: tx}}},
		},
	}
	return st, base, updated, tx, newAccounts, newDetail, form
}

func TestReadingApplyRefreshesAllDomains(t *testing.T) {
	st, _, updated, tx, newAccounts, newDetail, form := readingApplyFixture(t)
	newTx := tx
	newTx.Item = "湯包"
	newHome := view.HomeMonthData{
		Month: "2026-11",
		Days:  []view.DayGroup{{Date: "2026-11-12", Transactions: []view.TransactionView{{Row: newTx}}}},
	}
	r := reading{
		readFor:  readFor{month: "2026-11", today: "2026-11-12", account: "cash"},
		settings: updated,
		home:     newHome,
		accounts: newAccounts,
		detail:   &newDetail,
	}
	r.apply(&st)

	if got := len(st.CategoriesState.Categories.Peek().Tags); got != len(updated.Tags) {
		t.Errorf("reading.apply 應更新 Categories，標籤數 = %d，要 %d", got, len(updated.Tags))
	}
	if got := st.AccountsState.AccountPage.Peek().Months[0].Rows[0].Title; got != "麵包店二店・小籠包" {
		t.Errorf("reading.apply 應更新 AccountPage，Title = %q", got)
	}
	foundLunch := ""
	for _, c := range st.EntryState.Entry.Peek().Subcategories() {
		if c.ID == "lunch" {
			foundLunch = c.Name
		}
	}
	if foundLunch != "早午餐" {
		t.Errorf("reading.apply 應更新已開啟的 Entry，子類別 = %q，要 %q", foundLunch, "早午餐")
	}
	if got := st.HomeState.Home.Peek().Days[0].Rows[0].Title; got != "麵包店二店・湯包" {
		t.Errorf("reading.apply 應更新 Home，Title = %q", got)
	}
	if form.PastCount() != 0 || form.PastNote() != "已產生 12 次" {
		t.Errorf("reading.apply 應更新 RecurringForm 游標，PastCount=%d PastNote=%q", form.PastCount(), form.PastNote())
	}
}

func TestReadingApplyStaleMonthRefreshesCurrentHome(t *testing.T) {
	st, _, updated, _, newAccounts, newDetail, _ := readingApplyFixture(t)
	staleHome := view.HomeMonthData{Month: "2026-10"}
	r := reading{
		readFor:  readFor{month: "2026-10", today: "2026-11-12", account: "cash"},
		settings: updated,
		home:     staleHome,
		accounts: newAccounts,
		detail:   &newDetail,
	}
	r.apply(&st)

	home := st.HomeState.Home.Peek()
	if !home.Ready || len(home.Days) != 1 || home.Days[0].Date != "2026-11-12" || len(home.Days[0].Rows) != 1 {
		t.Fatalf("reading.apply 收到舊月份時應保留當月 Home 資料，實際 = %+v", home)
	}
	row := home.Days[0].Rows[0]
	if row.TxID != "tx-1" {
		t.Errorf("reading.apply 收到舊月份時不應替換當月交易，TxID = %q，要 %q", row.TxID, "tx-1")
	}
	if row.Title != "麵包店二店・小籠包" {
		t.Errorf("reading.apply 收到舊月份時應以新設定刷新當月 Home 店家名稱，Title = %q，要 %q", row.Title, "麵包店二店・小籠包")
	}
	if row.Swatch != 4 {
		t.Errorf("reading.apply 收到舊月份時應以新設定刷新當月 Home 子類別樣式，Swatch = %d，要 4", row.Swatch)
	}
}

func TestReadingApplyStaleMonthNoOpWhenHomeNotReceived(t *testing.T) {
	st := screen.New(true, "2026-11-12", screen.Preferences{}, screen.DefaultThemeStore())
	r := reading{
		readFor:  readFor{month: "2026-10", today: "2026-11-12"},
		settings: entrySettings(),
		home:     view.HomeMonthData{Month: "2026-10"},
	}
	r.apply(&st)

	if st.HomeState.Home.Peek().Ready {
		t.Fatal("當月尚未收到資料時，舊月份 reading 不應填入 Home")
	}
	st.RefreshHome()
	if st.HomeState.Home.Peek().Ready {
		t.Fatal("舊月份 reading 不應寫入 homeData")
	}
}
