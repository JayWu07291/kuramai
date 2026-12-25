package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type ledgerChange struct {
	name  string
	apply func(t *testing.T, a *app, changes ...rules.Change)
}

func bump(t *testing.T, a *app, times int) {
	t.Helper()
	for range times {
		commitReadingChanges(t, a, rules.SaveTag{Tag: rules.Tag{ID: "bump", Name: "墊版號"}})
	}
}

func ledgerVersion(t *testing.T, s *ledger.Store) int64 {
	t.Helper()
	v, err := s.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func forkedStore(t *testing.T, a *app, changes ...rules.Change) *ledger.Store {
	t.Helper()
	raw, _, err := a.back.store.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fork.db")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := ledger.Open(bg, path, ledger.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err := s.Commit(bg, changes, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	return s
}

func swapSnapshot(t *testing.T, a *app, extraVersions int, changes ...rules.Change) {
	t.Helper()
	fork := forkedStore(t, a, changes...)
	raw, _, err := fork.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	bump(t, a, 1+extraVersions)
	if got, want := ledgerVersion(t, a.back.store), ledgerVersion(t, fork)+int64(extraVersions); got != want {
		t.Fatalf("替換前版號 %d，要 %d", got, want)
	}
	if _, _, err := a.back.store.VerifyAndSwap(bg, raw, ledger.CurrentUserVersion, nil); err != nil {
		t.Fatal(err)
	}
}

var ledgerChangeKinds = []ledgerChange{
	{"一般寫入", commitReadingChanges},
	{"同版號替換", func(t *testing.T, a *app, changes ...rules.Change) { swapSnapshot(t, a, 0, changes...) }},
	{"還原較低版號", func(t *testing.T, a *app, changes ...rules.Change) { swapSnapshot(t, a, 3, changes...) }},
	{"更換帳本實例", func(t *testing.T, a *app, changes ...rules.Change) {
		next := *a.back
		next.store = forkedStore(t, a, changes...)
		old := a.back.store
		t.Cleanup(func() { _ = old.Close() })
		a.back = &next
		a.setBackend(&next)
	}},
}

func eachLedgerChange(t *testing.T, run func(t *testing.T, change func(t *testing.T, a *app, changes ...rules.Change))) {
	t.Helper()
	for _, c := range ledgerChangeKinds {
		t.Run(c.name, func(t *testing.T) { run(t, c.apply) })
	}
}

func settleReads(a *app, tt *appTester) {
	for range 4 {
		jobs(a).drainDB()
		tt.Frame()
	}
	tt.Advance(settleTime)
	tt.Frame()
}

func reloaded(a *app, tt *appTester) {
	a.reload()
	settleReads(a, tt)
}

func archivedAccount(t *testing.T, base rules.Settings, id string) rules.Change {
	t.Helper()
	p := findAccount(t, base, id)
	p.Archived = true
	return rules.SavePaymentAccount{Account: p}
}

func TestReplacingTheLedgerWhileCountingKeepsTheActualAmount(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, ...rules.Change)) {
		a, tt, _ := startedReadingApp(t)
		tap(t, tt, "帳戶", "現金")
		settleReads(a, tt)
		tap(t, tt, "盤點", "8", "0", "0")
		settleReads(a, tt)
		wantTexts(t, tt, "帳上餘額", "$-180", "$980", "$800")

		change(t, a, spend("more", today, "lunch", "", 20_000))
		reloaded(a, tt)
		wantTexts(t, tt, "帳上餘額", "$-200", "$1,000", "$800")
		noExactTexts(t, tt, "$980")
	})
}

func TestReplacingTheLedgerWhileSellingKeepsTheTypedAmounts(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, ...rules.Change)) {
		s := accountSettings()
		s.Categories = append(s.Categories, rules.Category{ID: "other-income", Kind: rules.KindIncome, Name: "其他"})
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.InvestGainLossID, CategoryID: "other-income", Kind: rules.KindIncome, Name: "投資損益", Swatch: 10, IsSystem: true})
		a, tt := startedApp(t, func(a *app) { a.defaults = &s })
		buy := func(id string, amount int64) rules.Change {
			return rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Transfer{Date: today, Item: "買進", FromAccountID: "esun", ToAccountID: "yuanta", Amount: amount}}
		}
		commitReadingChanges(t, a, buy("buy-1", 100_000))
		reloaded(a, tt)
		tap(t, tt, "帳戶", "元大證券")
		settleReads(a, tt)
		tap(t, tt, "賣出", "1", "2", "0", "OK", "8", "0")
		settleReads(a, tt)
		wantTexts(t, tt, "賣出日的成本 $100", "$120", "$80")

		change(t, a, buy("buy-2", 50_000))
		reloaded(a, tt)
		wantTexts(t, tt, "賣出日的成本 $150", "$120", "$80")
		noTexts(t, tt, "賣出日的成本 $100")
	})
}

func TestReplacingTheLedgerWhileRecordingUpdatesTheItemsAndKeepsTheInput(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, ...rules.Change)) {
		a, tt, _ := startedReadingApp(t)
		tap(t, tt, "記一筆", "午餐", "9", "0")
		settleReads(a, tt)
		wantTexts(t, tt, "小籠包", "$90")
		e := a.state.EntryState.Entry.Peek()
		e.TypeItem("自己打的品項")
		e.ChooseMerchant("bakery")
		e.TypeItem("自己打的品項")

		change(t, a, spend("more", today, "lunch", "", 20_000))
		reloaded(a, tt)
		wantTexts(t, tt, "便當", "小籠包", "自己打的品項", "$90", "麵包店", "現金")
	})
}

func TestReplacingTheLedgerWithAnArchivedAccountAsksToChooseAgain(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, ...rules.Change)) {
		a, tt, base := startedReadingApp(t)
		tap(t, tt, "記一筆", "午餐", "9", "0")
		settleReads(a, tt)
		e := a.state.EntryState.Entry.Peek()
		e.TypeItem("自己打的品項")
		tt.Frame()
		wantTexts(t, tt, "現金")

		change(t, a, archivedAccount(t, base, "cash"))
		reloaded(a, tt)
		wantTexts(t, tt, "付款帳戶", "自己打的品項", "$90")
		noExactTexts(t, tt, "現金", "玉山")
		tap(t, tt, "OK")
		tt.Frame()
		wantTexts(t, tt, "沒有存成：必須選擇一個付款帳戶")

		hidePad(t, tt)
		tap(t, tt, "付款", "玉山", "刷卡", "儲存")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "已儲存")
		if n := liveCount(t, a); n != 2 {
			t.Errorf("重選付款帳戶後帳本有 %d 筆，要 2 筆", n)
		}
	})
}

type readCounts struct{ overview, month, stats, search, account int }

func countReads(a *app) *readCounts {
	n := &readCounts{}
	a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		n.overview++
		return real
	}
	a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
		n.month++
		return real
	}
	a.hooks.stats = func(_ view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
		n.stats++
		return real
	}
	a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
		n.search++
		return real
	}
	a.hooks.account = func(_ view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
		n.account++
		return real
	}
	return n
}

func TestALedgerChangeRereadsOnlyTheOpenView(t *testing.T) {
	month := func(a *app, tt *appTester) {
		a.reloadMonth("2026-11")
		settleReads(a, tt)
	}
	for _, v := range []struct {
		name   string
		open   func(t *testing.T, a *app, tt *appTester)
		alone  readCounts
		before []string
		after  []string
		absent []string
	}{
		{
			name:   "都關閉",
			open:   func(*testing.T, *app, *appTester) {},
			alone:  readCounts{month: 1},
			before: []string{"麵包店・小籠包"}, after: []string{"便當"},
		},
		{
			name:   "統計",
			open:   func(t *testing.T, _ *app, tt *appTester) { tap(t, tt, "統計") },
			alone:  readCounts{month: 1, stats: 1},
			before: []string{"總支出", "$180"}, after: []string{"總支出", "$200"},
		},
		{
			name:   "預算",
			open:   func(t *testing.T, _ *app, tt *appTester) { tap(t, tt, "設定", "預算") },
			alone:  readCounts{month: 1, stats: 1},
			before: []string{"還沒有預算"}, after: []string{"還沒有預算"},
		},
		{
			name: "搜尋",
			open: func(t *testing.T, _ *app, tt *appTester) {
				click(t, tt, "搜尋")
				typeSearch(t, tt, "午餐")
			},
			alone:  readCounts{month: 1, search: 1},
			before: []string{"1 筆", "合計 $-180"}, after: []string{"2 筆", "合計 $-200"}, absent: []string{"1 筆"},
		},
		{
			name:   "付款帳戶",
			open:   func(t *testing.T, _ *app, tt *appTester) { tap(t, tt, "帳戶", "現金") },
			alone:  readCounts{month: 1, account: 1},
			before: []string{"小籠包", "$-180"}, after: []string{"便當", "小籠包", "$-200"},
		},
	} {
		t.Run(v.name, func(t *testing.T) {
			eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, ...rules.Change)) {
				for _, by := range []string{"完整刷新", "切月讀取"} {
					t.Run(by, func(t *testing.T) {
						a, tt, _ := startedReadingApp(t)
						v.open(t, a, tt)
						settleReads(a, tt)
						wantTexts(t, tt, v.before...)
						store := a.back.store

						change(t, a, spend("more", today, "lunch", "", 20_000))
						got := countReads(a)
						want := readCounts{overview: 1}
						if by == "完整刷新" {
							reloaded(a, tt)
						} else {
							month(a, tt)
							want = v.alone
							if a.back.store != store {
								want = readCounts{overview: 1, month: 1}
							}
						}
						wantTexts(t, tt, v.after...)
						noExactTexts(t, tt, v.absent...)
						if *got != want {
							t.Errorf("讀取次數 %+v，要 %+v", *got, want)
						}
						assertCleanReactivity(t, tt.Tester)
					})
				}
			})
		})
	}
}

func TestClosedViewsDoNotShowTheOldLedgerWhenOpenedAgain(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, ...rules.Change)) {
		a, tt, _ := startedReadingApp(t)
		tap(t, tt, "統計")
		settleReads(a, tt)
		wantTexts(t, tt, "總支出", "$180")
		tap(t, tt, "首頁")

		change(t, a, spend("more", today, "lunch", "", 20_000))
		got := countReads(a)
		reloaded(a, tt)
		if *got != (readCounts{overview: 1}) {
			t.Errorf("統計關閉時讀取次數 %+v，要只有完整刷新", *got)
		}
		tap(t, tt, "統計")
		tt.Frame()
		wantTexts(t, tt, "載入中")
		noTexts(t, tt, "總支出")
		settleReads(a, tt)
		wantTexts(t, tt, "總支出", "$200")
	})
}

func TestReadsFromAReplacedStoreAreReadAgain(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	click(t, tt, "搜尋")
	typeSearch(t, tt, "午餐")
	settleReads(a, tt)
	hr := &holdDBRunner{testRunner: jobs(a), hold: true}
	a.run = hr
	a.reload()
	hr.runWork(0)
	hr.hold = false

	ledgerChangeKinds[3].apply(t, a, spend("more", today, "lunch", "", 20_000))
	a.reloadMonth("2026-11")
	hr.drain()
	tt.Frame()
	hr.drain()
	tt.Frame()
	hr.release(0)
	for range 3 {
		hr.drain()
		tt.Frame()
	}
	wantTexts(t, tt, "2 筆", "合計 $-200")
	noExactTexts(t, tt, "1 筆")
	tap(t, tt, "返回", "帳戶")
	access(t, tt, "現金，$-200")
}

func TestAnArchivedAccountSeenByAnyReadAsksToChooseAgain(t *testing.T) {
	a, tt, base := startedReadingApp(t)
	tap(t, tt, "記一筆", "午餐", "9", "0")
	settleReads(a, tt)
	commitReadingChanges(t, a, archivedAccount(t, base, "cash"))
	a.reloadMonth("2026-11")
	settleReads(a, tt)
	wantTexts(t, tt, "付款帳戶", "$90")
	noExactTexts(t, tt, "現金", "玉山")
}

func TestAnOverviewOlderThanTheShownLedgerIsReadAgain(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	tap(t, tt, "帳戶")
	access(t, tt, "現金，$-180")
	hr := &holdDBRunner{testRunner: jobs(a), hold: true}
	a.run = hr
	a.reload()
	hr.runWork(0)
	hr.hold = false
	commitReadingChanges(t, a, spend("more", today, "lunch", "", 20_000))
	a.reloadMonth("2026-11")
	hr.drain()
	hr.release(0)
	hr.drain()
	tt.Frame()
	access(t, tt, "現金，$-200")
}

func reselecting(t *testing.T) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	hidePad(t, tt)
	tap(t, tt, "金額", "9", "0")
	hidePad(t, tt)
	s := entrySettings()
	s.PaymentAccounts[0].Archived = true
	useSettings(a, s)
	tt.Frame()
	tt.Advance(settleTime)
	return a, tt
}

func TestAnUnsetPaymentAccountIsDrawnMuted(t *testing.T) {
	a, tt := reselecting(t)
	darkest := func(text string) uint8 {
		t.Helper()
		box, ok := tt.Find(text)
		if !ok {
			t.Fatalf("沒有 %q：texts %q", text, tt.Texts())
		}
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 402
		low := uint8(255)
		for y := int(box.Y * sc); y < int((box.Y+box.H)*sc); y++ {
			for x := int(box.X * sc); x < int((box.X+box.W)*sc); x++ {
				low = min(low, img.RGBAAt(x, y).R)
			}
		}
		return low
	}
	muted := a.shell.look.Peek().light.TextMuted.R
	if got := darkest("付款帳戶"); got+3 < muted {
		t.Errorf("還沒選付款帳戶時，文字最深 %#x，要次要文字 %#x", got, muted)
	}
	a.state.EntryState.Entry.Peek().ChooseAccount("esun")
	tt.Frame()
	if got := darkest("玉山・刷卡"); got+3 >= muted {
		t.Errorf("選了付款帳戶後，文字最深 %#x，要一般文字", got)
	}
}
