package screen_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

const today = "2026-11-12"

func noon() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) }

func newApp(p screen.Preferences) *screen.App {
	a := screen.New(true, today, p, screen.DefaultThemeStore())
	return &a
}

func useSettings(a *screen.App, s rules.Settings) {
	a.ApplySettings(s, rules.Uses{}, recordedUses(s))
}

func recordedUses(s rules.Settings) rules.MerchantTagUses {
	last := map[string]rules.Prefill{}
	for _, m := range s.Merchants {
		if m.Last != (rules.Prefill{}) {
			last[m.ID] = m.Last
		}
	}
	return rules.MerchantTagUses{MerchantLast: last}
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

func sampleAccountsData() view.AccountsData {
	return view.AccountsData{
		CashAndBank: []view.AccountSummary{
			{Account: rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash, SortOrder: 1}, Balance: 0, OpeningDate: "2026-11-01"},
			{Account: rules.PaymentAccount{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD", SortOrder: 2}, Balance: -14_500_000},
		},
		Foreign: []view.AccountSummary{
			{Account: rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", Kind: rules.AccountCash, SortOrder: 3}, Balance: 49_000_000},
		},
	}
}

func summaries(accounts ...rules.PaymentAccount) view.AccountsData {
	var d view.AccountsData
	for _, p := range accounts {
		s := view.AccountSummary{Account: p}
		switch {
		case p.Archived:
			d.Archived = append(d.Archived, s)
		case p.Currency != rules.HomeCurrency:
			d.Foreign = append(d.Foreign, s)
		default:
			d.CashAndBank = append(d.CashAndBank, s)
		}
	}
	return d
}

func newEntry(t *testing.T, p screen.Preferences) *screen.App {
	t.Helper()
	a := newApp(p)
	a.OpenEntry(today)
	useSettings(a, entrySettings())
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
		t.Fatalf("不能儲存：%s", a.EntryState.Entry.Get().Change.Get().Error)
	}
	a.ChangeSent(sub.ID, nil)
	return sub
}

func saved(t *testing.T, a *screen.App) rules.Entry {
	t.Helper()
	if e := a.EntryState.Entry.Get(); e.SubcategoryID.Get() == "" && e.Kind.Get() != rules.KindTransfer {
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
	for _, d := range a.HomeState.Home.Get().Days {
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
	t.Fatalf("首頁沒有 %q：%+v", title, a.HomeState.Home.Get())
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
	var all []screen.AccountRow
	for _, g := range a.AccountsState.Accounts.Get().Groups {
		all = append(all, g.Rows...)
	}
	for _, r := range append(all, a.AccountsState.Accounts.Get().Archived...) {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("帳戶頁沒有 %s：%+v", id, a.AccountsState.Accounts.Get())
	return screen.AccountRow{}
}
