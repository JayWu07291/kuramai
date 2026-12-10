package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

const today = "2026-11-12"

func noon() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) }

func newApp(t *testing.T, dataDir string) *app {
	t.Helper()
	return &app{
		state:   screen.New(true, today, screen.LoadPreferences(dataDir), screen.LoadThemes(dataDir)),
		rates:   rates.New(rates.Config{Now: noon}),
		now:     noon,
		dataDir: dataDir,
	}
}

func offlineApp(t *testing.T) *app {
	t.Helper()
	return newApp(t, t.TempDir())
}

type appTester struct {
	*ui.Tester
	app *app
}

func (t *appTester) Frame() {
	t.app.bump()
	t.Tester.Frame()
}

func tester(a *app) *appTester { return &appTester{Tester: ui.NewTester(a.view, 402, 874), app: a} }

func click(t *testing.T, tt *appTester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
}

func tap(t *testing.T, tt *appTester, names ...string) {
	t.Helper()
	for _, name := range names {
		err := tt.Click(name)
		for i := 0; err != nil && i < 20; i++ {
			dy := float32(120)
			if i >= 10 {
				dy = -120
			}
			tt.Scroll(ui.Point{X: 200, Y: 300}, 0, dy)
			err = tt.Click(name)
		}
		if err != nil {
			t.Fatalf("點不到 %q：%v", name, err)
		}
	}
}

func wantTexts(t *testing.T, tt *appTester, want ...string) {
	t.Helper()
	for _, w := range want {
		if !tt.HasText(w) {
			t.Errorf("沒有 %q：texts %q", w, tt.Texts())
		}
	}
}

func wantPrefix(t *testing.T, tt *appTester, prefix string) {
	t.Helper()
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, prefix) }) {
		t.Errorf("沒有 %q 開頭的文字：texts %q", prefix, tt.Texts())
	}
}

func noTexts(t *testing.T, tt *appTester, absent ...string) {
	t.Helper()
	for _, w := range absent {
		if tt.HasText(w) {
			t.Errorf("有 %q：texts %q", w, tt.Texts())
		}
	}
}

func noButtons(t *testing.T, tt *appTester, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, ok := tt.Find(name); ok {
			t.Errorf("有 %q", name)
		}
	}
}

func entrySettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash, SortOrder: 1},
			{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD", SortOrder: 2},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", Kind: rules.AccountCash, SortOrder: 3},
		},
		Categories: []rules.Category{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食"},
			{ID: "pay", Kind: rules.KindIncome, Name: "薪水"},
		},
		Subcategories: []rules.Subcategory{
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐"},
			{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐"},
			{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資"},
		},
		Tags:      []rules.Tag{{ID: "trip", Name: "旅行"}},
		Merchants: []rules.Merchant{{ID: "bakery", Name: "麵包店"}},
	}
}

func homeShows(t *testing.T, h screen.Home) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	h.Ready = true
	a.state.Home = h
	return a, tester(a)
}

func useSettings(a *app, s rules.Settings) {
	a.state.SetSettings(s, rules.Uses{}, rules.MerchantTagUses{})
}

func monthOf(rows ...rules.TransactionRow) view.HomeMonthData {
	m := view.HomeMonthData{Month: "2026-11"}
	for _, r := range rows {
		if n := len(m.Days); n == 0 || m.Days[n-1].Date != r.Date {
			m.Days = append(m.Days, view.DayGroup{Date: r.Date})
		}
		d := &m.Days[len(m.Days)-1]
		d.Transactions = append(d.Transactions, view.TransactionView{Row: r})
	}
	return m
}

func entryApp(t *testing.T) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	tt := tester(a)
	click(t, tt, "記一筆")
	useSettings(a, entrySettings())
	tt.Frame()
	return a, tt
}
