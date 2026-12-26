package main

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const today = "2026-11-12"

func noon() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) }

func newApp(t *testing.T, dataDir string) *app {
	t.Helper()
	return &app{
		state:    screen.New(true, today, screen.LoadPreferences(dataDir), screen.LoadThemes(dataDir)),
		about:    about{channel: "test"},
		rates:    rates.New(rates.Config{Now: noon, URLs: []string{"http://127.0.0.1:1/{tag}/{code}"}}),
		now:      noon,
		dataDir:  dataDir,
		platform: &fakePlatform{},
		creds:    ksync.NewMemoryCredStore(),
		run:      &testRunner{},
	}
}

type testJob struct {
	net bool
	run func()
}

type testRunner struct {
	jobs   []testJob
	timers []*testTimer
}

type testTimer struct {
	d    time.Duration
	fn   func()
	done bool
}

func (r *testRunner) enqueue(net bool, work func(ctx context.Context), then func()) {
	r.jobs = append(r.jobs, testJob{net: net, run: func() {
		work(context.Background())
		then()
	}})
}

func (r *testRunner) doDB(work func(ctx context.Context), then func()) {
	r.enqueue(false, work, then)
}

func (r *testRunner) doNet(work func(ctx context.Context), then func()) {
	r.enqueue(true, work, then)
}

func (r *testRunner) waitUser(work func(ctx context.Context), then func()) {
	r.enqueue(true, work, then)
}

func (r *testRunner) drain() {
	for len(r.jobs) > 0 {
		job := r.jobs[0]
		r.jobs = r.jobs[1:]
		job.run()
	}
}

func (r *testRunner) stepKind(net bool) bool {
	idx := slices.IndexFunc(r.jobs, func(j testJob) bool { return j.net == net })
	if idx < 0 {
		return false
	}
	job := r.jobs[idx]
	r.jobs = slices.Delete(r.jobs, idx, idx+1)
	job.run()
	return true
}

func (r *testRunner) drainKind(net bool) {
	for r.stepKind(net) {
	}
}

func (r *testRunner) drainDB()  { r.drainKind(false) }
func (r *testRunner) drainNet() { r.drainKind(true) }
func (r *testRunner) stepDB() bool {
	return r.stepKind(false)
}

func (r *testRunner) dbQueued() int {
	n := 0
	for _, j := range r.jobs {
		if !j.net {
			n++
		}
	}
	return n
}

func (r *testRunner) after(d time.Duration, fn func()) func() {
	tm := &testTimer{d: d, fn: fn}
	r.timers = append(r.timers, tm)
	return func() { tm.done = true }
}

func (r *testRunner) fireCancelled() {
	timers := r.timers
	r.timers = nil
	for _, tm := range timers {
		tm.fn()
	}
}

func (r *testRunner) fire() {
	timers := r.timers
	r.timers = nil
	for _, tm := range timers {
		if !tm.done {
			tm.done = true
			tm.fn()
		}
	}
}

func (r *testRunner) waiting() []time.Duration {
	var out []time.Duration
	for _, tm := range r.timers {
		if !tm.done {
			out = append(out, tm.d)
		}
	}
	return out
}

type fakePlatform struct {
	clipboard  string
	cleared    int
	offline    bool
	haptics    []HapticKind
	excluded   []string
	tasks      []string
	tasksEnded int
	openedURLs []string
	openErr    error
	netChanged func(bool)
	picked     string
	scan       func(string)
	cameraErr  error
	cameraOff  int
}

func (p *fakePlatform) ClipboardRead() string      { return p.clipboard }
func (p *fakePlatform) ClipboardWrite(text string) { p.clipboard = text }
func (p *fakePlatform) ClipboardClear()            { p.clipboard = ""; p.cleared++ }
func (p *fakePlatform) Online() bool               { return !p.offline }
func (p *fakePlatform) Haptic(kind HapticKind)     { p.haptics = append(p.haptics, kind) }
func (p *fakePlatform) OpenExternal(rawURL string) error {
	p.openedURLs = append(p.openedURLs, rawURL)
	return p.openErr
}
func (p *fakePlatform) ExcludeFromBackup(path string) error {
	p.excluded = append(p.excluded, path)
	return nil
}

func (p *fakePlatform) OnNetworkChanged(fn func(bool)) func() {
	p.netChanged = fn
	return func() { p.netChanged = nil }
}

func (p *fakePlatform) BeginBackgroundTask(name string) io.Closer {
	p.tasks = append(p.tasks, name)
	return closerFunc(func() error { p.tasksEnded++; return nil })
}

func (p *fakePlatform) PickColor(_ context.Context, _ *mygo.Window, initialHex string) (iosnative.ColorPick, error) {
	if p.picked != "" {
		return iosnative.ColorPick{Hex: p.picked, Picked: true}, nil
	}
	return iosnative.ColorPick{Hex: initialHex}, nil
}

func (p *fakePlatform) OpenCameraScanner(_ *mygo.Window, onCode func(string)) (func(), io.Closer, error) {
	if p.cameraErr != nil {
		return nil, nil, p.cameraErr
	}
	p.scan = onCode
	return func() {}, closerFunc(func() error { p.scan = nil; p.cameraOff++; return nil }), nil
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
	t.Tester.Frame()
}

var testReduceMotion = true

func enableMotion(t *testing.T) {
	t.Helper()
	prev := testReduceMotion
	testReduceMotion = false
	t.Cleanup(func() { testReduceMotion = prev })
}

func tester(a *app) *appTester {
	return &appTester{Tester: ui.NewTesterWith(a.view, 402, 874, ui.TesterOptions{
		Preferences:  ui.Preferences{ReduceMotion: testReduceMotion, ReduceTransparency: testReduceMotion},
		ReduceMotion: testReduceMotion,
	}), app: a}
}

const settleTime = 600 * time.Millisecond

func settle(tt *appTester) {
	if tt.Animating() || tt.FrameRequested() {
		tt.Advance(settleTime)
		return
	}
	if d, ok := tt.NextTimer(); ok && d <= settleTime {
		tt.Advance(settleTime)
	}
}

func hidePad(t *testing.T, tt *appTester) {
	t.Helper()
	settle(tt)
	r, ok := tt.Find("往下滑關掉計算機")
	if !ok {
		t.Fatalf("沒有計算機的拉桿：texts %q", tt.Texts())
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	for dy := float32(40); dy <= 200; dy += 40 {
		tt.MoveTo(ui.Point{X: at.X, Y: at.Y + dy})
		tt.Tester.Frame()
	}
	tt.Release(ui.Point{X: at.X, Y: at.Y + 200})
	if testReduceMotion {
		settle(tt)
	} else {
		tt.Advance(2 * time.Second)
	}
	tt.Frame()
	if _, ok := tt.Find("AC"); ok {
		t.Fatal("往下拉計算機後，計算機還在")
	}
}

func click(t *testing.T, tt *appTester, name string) {
	t.Helper()
	settle(tt)
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
}

func tap(t *testing.T, tt *appTester, names ...string) {
	t.Helper()
	for _, name := range names {
		settle(tt)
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
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐", Swatch: 1},
			{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐", Swatch: 1},
			{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資", Swatch: 7},
		},
		Tags:      []rules.Tag{{ID: "trip", Name: "旅行"}},
		Merchants: []rules.Merchant{{ID: "bakery", Name: "麵包店"}},
	}
}

func homeShows(t *testing.T, h screen.Home) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	h.Ready = true
	a.state.HomeState.Home.Set(h)
	return a, tester(a)
}

func useSettings(a *app, s rules.Settings) {
	a.state.ApplySettings(s, rules.Uses{}, rules.MerchantTagUses{})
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
	a.state.HomeState.Home.Set(screen.Home{Ready: true})
	tt := tester(a)
	click(t, tt, "記一筆")
	useSettings(a, entrySettings())
	tt.Frame()
	settle(tt)
	return a, tt
}

func commitExpense(t *testing.T, a *app, id, date, item string, amount int64) {
	t.Helper()
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Expense{
			Date: date, Item: item, SubcategoryID: "lunch", PaymentAccountID: "cash",
			PaymentMethod: rules.MethodCash, Amount: amount, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
}
