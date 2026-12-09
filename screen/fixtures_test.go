package screen_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

const today = "2026-11-12"

func noon() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) }

func newApp(p screen.Preferences) *screen.App {
	a := screen.New(true, today, p)
	return &a
}

func noSave(screen.Preferences) error { return nil }

func saveTo(dir string) func(screen.Preferences) error {
	return func(p screen.Preferences) error { return p.Save(dir) }
}

func entrySettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash, SortOrder: 1},
			{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD", SortOrder: 2},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", Kind: rules.AccountCash, SortOrder: 3},
			{ID: "old", Name: "舊帳戶", Kind: rules.AccountBank, Currency: "TWD", SortOrder: 4, Archived: true},
		},
		Categories: []rules.Category{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食", Icon: "utensils", SortOrder: 1},
			{ID: "transport", Kind: rules.KindExpense, Name: "交通", Icon: "train-front", SortOrder: 2},
			{ID: "other", Kind: rules.KindExpense, Name: "其他", Icon: "ellipsis", SortOrder: 9},
			{ID: "pay", Kind: rules.KindIncome, Name: "薪水", Icon: "briefcase", SortOrder: 1},
			{ID: "other-income", Kind: rules.KindIncome, Name: "其他", Icon: "ellipsis", SortOrder: 4},
		},
		Subcategories: []rules.Subcategory{
			{ID: "breakfast", CategoryID: "food", Kind: rules.KindExpense, Name: "早餐", Swatch: 1, SortOrder: 1},
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐", Swatch: 1, SortOrder: 2},
			{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐", Swatch: 1, SortOrder: 3},
			{ID: "late-night", CategoryID: "food", Kind: rules.KindExpense, Name: "宵夜", Swatch: 1, SortOrder: 4},
			{ID: "drinks", CategoryID: "food", Kind: rules.KindExpense, Name: "飲料", Swatch: 1, SortOrder: 5},
			{ID: "snacks", CategoryID: "food", Kind: rules.KindExpense, Name: "零食", Swatch: 1, SortOrder: 6},
			{ID: "gone", CategoryID: "food", Kind: rules.KindExpense, Name: "封存的點心", Swatch: 1, Archived: true, SortOrder: 7},
			{ID: "bus", CategoryID: "transport", Kind: rules.KindExpense, Name: "公車", Swatch: 1, SortOrder: 1},
			{ID: "taxi", CategoryID: "transport", Kind: rules.KindExpense, Name: "計程車", Swatch: 1, SortOrder: 2},
			{ID: "misc", CategoryID: "other", Kind: rules.KindExpense, Name: "雜項", Swatch: 1, SortOrder: 1},
			{ID: rules.FxGainLossID, CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", Swatch: 10, SortOrder: 98, IsSystem: true},
			{ID: rules.UnrecordedExpenseID, CategoryID: "other", Kind: rules.KindExpense, Name: "未記錄的現金支出", Swatch: 10, SortOrder: 99, IsSystem: true},
			{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資", Swatch: 1, SortOrder: 1},
			{ID: "family", CategoryID: "other-income", Kind: rules.KindIncome, Name: "家人給", Swatch: 1, SortOrder: 1},
		},
		Tags: []rules.Tag{{ID: "non-essential", Name: "非必要"}, {ID: "trip", Name: "旅行"}},
		Merchants: []rules.Merchant{
			{ID: "bakery", Name: "麵包店", Last: rules.Prefill{SubcategoryID: "bus", PaymentAccountID: "esun", Item: "可頌"}},
			{ID: "dintaifung", Name: "鼎泰豐"},
		},
	}
}

func sampleAccountsData() screen.AccountsData {
	return screen.AccountsData{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash, SortOrder: 1},
			{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD", SortOrder: 2},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", Kind: rules.AccountCash, SortOrder: 3},
		},
		Balances: []screen.AccountBalance{
			{PaymentAccountID: "cash", Amount: 0},
			{PaymentAccountID: "esun", Amount: -14_500_000},
			{PaymentAccountID: "cash-jpy", Amount: 49_000_000},
		},
		Openings: map[string]screen.Opening{
			"cash": {Date: "2026-11-01", Amount: 1_000_000},
		},
	}
}

func newEntry(t *testing.T, p screen.Preferences) *screen.App {
	t.Helper()
	a := newApp(p)
	a.OpenEntry(today)
	a.EntrySettingsRead(entrySettings(), nil)
	return a
}

func press(e *screen.Entry, keys ...screen.CalcKey) {
	for _, k := range keys {
		e.Press(k)
	}
}

func names(choices []screen.Choice) []string {
	var out []string
	for _, c := range choices {
		out = append(out, c.Name)
	}
	return out
}

func save(t *testing.T, a *screen.App) screen.Submission {
	t.Helper()
	sub, ok := a.EntrySave(noon(), noSave)
	if !ok {
		t.Fatalf("不能儲存：%s", a.Entry.Error)
	}
	return sub
}

func saved(t *testing.T, a *screen.App) rules.Entry {
	t.Helper()
	if e := a.Entry; e.SubcategoryID == "" && e.Kind != rules.KindTransfer {
		e.ChooseSubcategory(e.Subcategories()[0].ID)
	}
	return save(t, a).Changes[0].(rules.NewTransaction).Entry
}

func sameEntry(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}

func allRows(a *screen.App) []screen.HomeRow {
	var out []screen.HomeRow
	for _, d := range a.Home.Content.Days {
		out = append(out, d.Rows...)
	}
	return out
}

func row(t *testing.T, a *screen.App, title string) screen.HomeRow {
	t.Helper()
	for _, r := range allRows(a) {
		if r.Title == title {
			return r
		}
	}
	t.Fatalf("首頁沒有 %q：%+v", title, a.Home.Content)
	return screen.HomeRow{}
}

func hasRow(a *screen.App, title string) bool {
	for _, r := range allRows(a) {
		if r.Title == title {
			return true
		}
	}
	return false
}

func account(t *testing.T, a *screen.App, id string) screen.AccountRow {
	t.Helper()
	for _, r := range append(a.Accounts.Content.Active, a.Accounts.Content.Archived...) {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("帳戶頁沒有 %s：%+v", id, a.Accounts.Content)
	return screen.AccountRow{}
}
