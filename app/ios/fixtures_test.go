package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

const today = "2026-11-12"

func noon() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) }

const offline = "http://127.0.0.1:1"

func newApp(t *testing.T, worker, cacheDir, dataDir string) *app {
	t.Helper()
	return &app{
		state:   screen.New(true, true, today, screen.LoadPreferences(dataDir)),
		sync:    syncer.New(syncer.Config{BaseURL: worker, HTTP: http.DefaultClient, CacheDir: cacheDir, Now: noon, Sleep: func(context.Context, time.Duration) error { return nil }, Actor: "iphone"}),
		dataDir: dataDir,
	}
}

func offlineApp(t *testing.T) *app {
	t.Helper()
	return newApp(t, offline, t.TempDir(), t.TempDir())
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
			{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, SortOrder: 1},
			{ID: "esun", Name: "玉山", Currency: "TWD", SortOrder: 2},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true, SortOrder: 3},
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
	a.state.Home.Loaded, a.state.Home.Content = true, h
	return a, tester(a)
}

func entryApp(t *testing.T) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	tt := tester(a)
	click(t, tt, "記一筆")
	a.state.EntrySettingsRead(entrySettings(), nil)
	tt.Frame()
	return a, tt
}

func failedApp(t *testing.T, change func(o *screen.Outgoing)) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	a.state.HomeRead("2026-11", syncer.Month{Settings: entrySettings()}, nil)
	a.state.Entry.Press("8")
	a.state.Entry.Press("0")
	a.state.Entry.ChooseSubcategory("dinner")
	a.state.Entry.ChooseAccount("esun")
	sub, ok := a.state.EntrySave(noon(), a.savePreferences)
	if !ok {
		t.Fatalf("不能儲存：%s", a.state.Entry.Error)
	}
	a.state.EntrySent(sub.ID, 0, errors.New("連不上"))
	if change != nil {
		change(a.state.Failed()[0])
	}
	tt.Frame()
	return a, tt
}
