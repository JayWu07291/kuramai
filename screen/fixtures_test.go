package screen_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

const today = "2026-11-12"

func noon() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) }

func newSync(t *testing.T, worker string) *syncer.Sync {
	t.Helper()
	return syncer.New(syncer.Config{
		BaseURL:  worker,
		HTTP:     http.DefaultClient,
		CacheDir: t.TempDir(),
		Now:      noon,
		Sleep:    func(context.Context, time.Duration) error { return nil },
		Actor:    "iphone",
		RateURLs: []string{"http://127.0.0.1:1/{tag}/{code}.json"},
	})
}

func newApp(p screen.Preferences) *screen.App {
	a := screen.New(true, true, today, p)
	return &a
}

func noSave(screen.Preferences) error { return nil }

func saveTo(dir string) func(screen.Preferences) error {
	return func(p screen.Preferences) error { return p.Save(dir) }
}

func entrySettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, SortOrder: 1},
			{ID: "esun", Name: "玉山", Currency: "TWD", SortOrder: 2},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true, SortOrder: 3},
			{ID: "old", Name: "舊帳戶", Currency: "TWD", SortOrder: 4, Archived: true},
		},
		Categories: []rules.Category{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食"},
			{ID: "transport", Kind: rules.KindExpense, Name: "交通"},
			{ID: "pay", Kind: rules.KindIncome, Name: "薪水"},
		},
		Subcategories: []rules.Subcategory{
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐"},
			{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐"},
			{ID: "gone", CategoryID: "food", Kind: rules.KindExpense, Name: "封存的點心", Archived: true},
			{ID: "bus", CategoryID: "transport", Kind: rules.KindExpense, Name: "公車"},
			{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資"},
			{ID: rules.FxGainLossID, CategoryID: "food", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true},
		},
		Tags:      []rules.Tag{{ID: "non-essential", Name: "非必要"}, {ID: "trip", Name: "旅行"}},
		Merchants: []rules.Merchant{{ID: "bakery", Name: "麵包店", Last: rules.Prefill{SubcategoryID: "bus", PaymentAccountID: "esun", Item: "可頌"}}},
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

func save(t *testing.T, a *screen.App) syncer.Submission {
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

type sentCommit struct {
	CommitID string     `json:"commitId"`
	Rows     rules.Rows `json:"rows"`
}

func workerSync(t *testing.T) (*syncer.Sync, func() []sentCommit) {
	t.Helper()
	reads := fakeworker.New(t)
	var commits []sentCommit
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			reads.Config.Handler.ServeHTTP(w, r)
			return
		}
		var c sentCommit
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			t.Error(err)
		}
		commits = append(commits, c)
		_, _ = w.Write([]byte(`{"ledgerVersion":10}`))
	}))
	t.Cleanup(srv.Close)
	return newSync(t, srv.URL), func() []sentCommit { return commits }
}

func entrySent(a *screen.App, s *syncer.Sync, sub syncer.Submission, version int, err error) {
	p, ok := a.EntrySent(sub.ID, version, err)
	if !ok {
		return
	}
	m, cached := s.CachedMonth(a.Month)
	a.SentMonthCached(p, m, cached)
}

func send(t *testing.T, a *screen.App, s *syncer.Sync) {
	t.Helper()
	sub := save(t, a)
	version, err := s.Send(t.Context(), sub)
	entrySent(a, s, sub, version, err)
	if err != nil {
		t.Fatal(err)
	}
}

func openEntry(t *testing.T, a *screen.App, s *syncer.Sync) {
	t.Helper()
	a.OpenEntry(s.Today())
	st, err := s.ReadSettings(t.Context())
	a.EntrySettingsRead(st, err)
}

func homeWithEntry(t *testing.T) (*screen.App, *syncer.Sync) {
	t.Helper()
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	m, err := s.ReadMonth(t.Context(), "2026-11")
	a.HomeRead("2026-11", m, err)
	showCached(a, s)
	acc, err := s.ReadAccounts(t.Context())
	a.AccountsRead(acc, err)
	openEntry(t, a, s)
	press(a.Entry, "8", "0")
	a.Entry.ChooseCategory("food")
	a.Entry.ChooseSubcategory("dinner")
	a.Entry.ChooseAccount("esun")
	return a, s
}

func failedEntry(t *testing.T, err error) (*screen.App, *syncer.Sync) {
	t.Helper()
	a, s := homeWithEntry(t)
	entrySent(a, s, save(t, a), 0, err)
	return a, s
}

func unconfirmed(t *testing.T) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer srv.Close()
	reads := fakeworker.New(t)
	s := newSync(t, proxy(t, reads, srv))
	_, err := s.Send(t.Context(), syncer.Submission{ID: "x", Changes: []rules.Change{rules.NewTransaction{TxID: "x", CreatedAt: time.Now(), Entry: rules.Transfer{
		Date: today, FromAccountID: "esun", ToAccountID: "taishin", Amount: 1_000,
	}}}})
	var unconfirmed *syncer.UnconfirmedError
	if !errors.As(err, &unconfirmed) {
		t.Fatalf("錯誤 %v", err)
	}
	return err
}

func proxy(t *testing.T, reads, writes *httptest.Server) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writes.Config.Handler.ServeHTTP(w, r)
			return
		}
		reads.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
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

func showCached(a *screen.App, s *syncer.Sync) {
	a.HomeCached(s.CachedMonth(a.Month))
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
