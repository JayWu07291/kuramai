package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/internal/guitest"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
)

const (
	e2eWait     = 15 * time.Second
	settleLimit = 3 * time.Second
	e2eLedger   = "test.db"
)

var e2eBinary struct {
	once sync.Once
	dir  string
	path string
	err  error
}

func buildHeadlessApp(dir, tags string) (string, error) {
	path := filepath.Join(dir, "kuramai-e2e.exe")
	out, err := exec.Command("go", "build", "-buildvcs=false", "-tags", tags, "-o", path, ".").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("編譯 -tags %q 失敗：%w\n%s", tags, err, out)
	}
	return path, nil
}

func executableTempDir() (string, error) {
	const pattern = "kuramai-e2e-*"
	if self, err := os.Executable(); err == nil {
		if dir, err := os.MkdirTemp(filepath.Dir(self), pattern); err == nil {
			return dir, nil
		}
	}
	return os.MkdirTemp("", pattern)
}

func headlessApp(t *testing.T) string {
	t.Helper()
	e2eBinary.once.Do(func() {
		if e2eBinary.dir, e2eBinary.err = executableTempDir(); e2eBinary.err == nil {
			e2eBinary.path, e2eBinary.err = buildHeadlessApp(e2eBinary.dir, "e2e")
		}
	})
	if e2eBinary.err != nil {
		t.Fatal(e2eBinary.err)
	}
	return e2eBinary.path
}

func removeHeadlessApp() {
	if e2eBinary.dir != "" {
		_ = os.RemoveAll(e2eBinary.dir)
	}
}

type guiDriver struct {
	t *testing.T
	*guitest.Client
}

func (g guiDriver) must(err error) {
	g.t.Helper()
	if err != nil {
		g.t.Fatal(err)
	}
}

func (g guiDriver) press(keys ...string) {
	g.t.Helper()
	for _, key := range keys {
		g.must(g.WaitKey(e2eWait, key))
		g.must(g.Press(key))
	}
}

func (g guiDriver) see(keys ...string) {
	g.t.Helper()
	for _, key := range keys {
		g.must(g.WaitKey(e2eWait, key))
	}
}

func (g guiDriver) read(texts ...string) {
	g.t.Helper()
	for _, text := range texts {
		g.must(g.WaitText(e2eWait, text))
	}
}

func (g guiDriver) noDuplicateKeys(screen, see string) {
	g.t.Helper()
	var dup map[string]int
	if err := g.WaitUntil(settleLimit, "「"+screen+"」轉場後有 "+see+"、沒有重複的 key", func(nodes []guitest.Node) bool {
		dup = guitest.DuplicateKeys(nodes)
		return len(nodes) > 0 && guitest.HasKey(nodes, see) && len(dup) == 0
	}); err != nil {
		g.t.Errorf("重複的 key %v：%v", dup, err)
	}
}

func (g guiDriver) addCashAccount(name string) {
	g.t.Helper()
	g.press("tab-accounts", "新增付款帳戶")
	g.see("account-form")
	g.must(g.Fill("field-名稱", name))
	g.press("新增")
	g.must(g.WaitGone(e2eWait, "account-form"))
	g.read(name)
}

func (g guiDriver) enterLunch() {
	g.t.Helper()
	g.press("tab-entry", "lunch", "calc-1", "calc-2", "calc-0")
}

func (g guiDriver) saveEntry(button string) {
	g.t.Helper()
	g.press(button)
	g.must(g.WaitGone(e2eWait, "entry-layer"))
}

func (g guiDriver) find(desc string, match func(guitest.Node) bool) guitest.Node {
	g.t.Helper()
	var found guitest.Node
	g.must(g.WaitUntil(e2eWait, desc, func(nodes []guitest.Node) bool {
		i := slices.IndexFunc(nodes, match)
		if i >= 0 {
			found = nodes[i]
		}
		return i >= 0
	}))
	return found
}

func (g guiDriver) pickFirst() string {
	g.t.Helper()
	choice := g.find("可以選的列", func(n guitest.Node) bool {
		return strings.HasPrefix(n.Label, "選 ") && strings.HasSuffix(guitest.KeyString(n.Key), "-row")
	})
	g.must(g.PressID(choice.ID))
	return choice.Label
}

func (g guiDriver) picked(label string) {
	g.t.Helper()
	g.find("勾著「"+label+"」", func(n guitest.Node) bool { return n.Label == label && n.Is("checked") })
}

func launchApp(t *testing.T, opts guitest.LaunchOptions) (*guitest.App, guiDriver) {
	t.Helper()
	opts.Binary = headlessApp(t)
	app := guitest.Launch(t, opts)
	return app, guiDriver{t, app.Client}
}

func TestHeadlessE2EAccountEntryAndRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	app, g := launchApp(t, guitest.LaunchOptions{DataDir: dir})
	g.read("帳本還是空的")
	g.noDuplicateKeys("空的首頁", "tab-home")
	g.addCashAccount("現金")
	g.enterLunch()
	g.saveEntry("calc-ok")
	g.press("tab-home")
	g.read("$-120", "午餐")
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}

	settings, rows := readLedger(t, dir)
	if !slices.ContainsFunc(settings.PaymentAccounts, func(p rules.PaymentAccount) bool { return p.Name == "現金" && p.Currency == "TWD" }) {
		t.Errorf("帳本裡沒有付款帳戶「現金」：%+v", settings.PaymentAccounts)
	}
	rows = slices.DeleteFunc(rows, func(r view.ExportRow) bool { return r.Kind != rules.KindExpense })
	if len(rows) != 1 || rows[0].SubcategoryName != "午餐" || rows[0].AccountLabel != "現金" || rows[0].TWDAmount != 120_000 {
		t.Errorf("帳本裡的支出 %+v，要 1 筆從現金付的午餐 120 元", rows)
	}

	_, g = launchApp(t, guitest.LaunchOptions{DataDir: dir})
	g.read("$-120", "午餐")
}

func withLedger(t *testing.T, dir string, opts ledger.OpenOptions, use func(*ledger.Store) error) {
	t.Helper()
	store, err := ledger.Open(bg, filepath.Join(dir, e2eLedger), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := use(store); err != nil {
		t.Fatal(err)
	}
}

func readLedger(t *testing.T, dir string) (settings rules.Settings, rows []view.ExportRow) {
	t.Helper()
	withLedger(t, dir, ledger.OpenOptions{}, func(store *ledger.Store) (err error) {
		if settings, err = store.Settings(bg); err != nil {
			return err
		}
		rows, err = store.ExportTransactions(bg)
		return err
	})
	return settings, rows
}

func seedLedger(t *testing.T, dir string) {
	t.Helper()
	defaults := rules.DefaultSettings()
	withLedger(t, dir, ledger.OpenOptions{Defaults: &defaults}, func(store *ledger.Store) error {
		_, err := seed.Populate(bg, store, time.Now())
		return err
	})
}

func TestHeadlessE2EDuplicateKeysAcrossScreens(t *testing.T) {
	t.Parallel()
	type stop struct {
		screen string
		press  []string
		see    string
	}
	tour := func(t *testing.T, g guiDriver, stops []stop) {
		t.Helper()
		for _, s := range stops {
			g.press(s.press...)
			g.see(s.see)
			g.noDuplicateKeys(s.screen, s.see)
		}
	}
	t.Run("空帳本", func(t *testing.T) {
		t.Parallel()
		_, g := launchApp(t, guitest.LaunchOptions{})
		tour(t, g, []stop{
			{"首頁", nil, "empty-帳本還是空的"},
			{"統計", []string{"tab-stats"}, "empty-還沒有可以統計的交易"},
			{"帳戶", []string{"tab-accounts"}, "empty-還沒有付款帳戶"},
			{"新增付款帳戶", []string{"新增付款帳戶"}, "account-form"},
			{"設定", []string{"返回", "tab-settings"}, "sync-section"},
			{"同步與備份", []string{"sync"}, "sync-page"},
			{"定期交易", []string{"返回", "recurring"}, "recurring-page"},
			{"預算", []string{"返回", "budget"}, "budget-page"},
			{"記一筆", []string{"返回", "tab-entry"}, "entry-save"},
			{"店家", []string{"類別和標籤", "merchants"}, "empty-還沒有店家"},
		})
	})
	t.Run("有資料的帳本", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		seedLedger(t, dir)
		_, g := launchApp(t, guitest.LaunchOptions{DataDir: dir, Env: []string{"HTTPS_PROXY=http://127.0.0.1:1"}})
		tour(t, g, []stop{
			{"首頁", nil, "first"},
			{"月曆", []string{"切換到月曆"}, "切換到列表"},
			{"搜尋", []string{"搜尋"}, "search-page"},
			{"統計", []string{"返回", "tab-stats"}, "stats-ring"},
			{"統計長條圖", []string{"改看長條圖"}, "改看圓環圖"},
			{"主類別統計", []string{"stat-food"}, "stats-category"},
			{"全部店家", []string{"返回", "all-merchants"}, "stats-merchants"},
			{"收入統計", []string{"返回", "income"}, "legend-secondhand"},
			{"結餘統計", []string{"balance"}, "balance-list"},
			{"帳戶", []string{"tab-accounts"}, "account-cash"},
			{"帳戶頁", []string{"account-cash"}, "account-page"},
			{"新增付款帳戶", []string{"返回", "新增付款帳戶"}, "account-form"},
			{"期初金額計算機", []string{"opening-amount"}, "calc-ok"},
			{"設定", []string{"返回", "tab-settings"}, "sync-section"},
			{"同步與備份", []string{"sync"}, "sync-page"},
			{"預算", []string{"返回", "budget"}, "budget-rows"},
			{"設定預算", []string{"設定預算"}, "budget-form"},
			{"定期交易", []string{"返回", "返回", "recurring"}, "recurring-page"},
			{"新增定期交易", []string{"新增定期交易"}, "recurring-form"},
			{"每週", []string{"weekly"}, "weekdays"},
			{"每月", []string{"monthly"}, "month-days"},
			{"每年", []string{"yearly"}, "year-date"},
			{"到某天", []string{"until"}, "date-text-結束日"},
			{"主題", []string{"返回", "返回", "theme"}, "themes-page"},
			{"淺色主題", []string{"淺色模式"}, "theme-picker"},
			{"新增淺色主題", []string{"新增淺色主題"}, "theme-editor"},
			{"記一筆", []string{"返回", "返回", "返回", "tab-entry"}, "lunch"},
			{"選店家", []string{"merchant"}, "merchants"},
		})
		merchant := g.pickFirst()
		tour(t, g, []stop{{"換店家", []string{"merchant"}, "none-row"}})
		g.picked(merchant)
		tour(t, g, []stop{{"選品項", []string{"none-row", "lunch", "more-items"}, "items"}})
		item := g.pickFirst()
		tour(t, g, []stop{{"換品項", []string{"more-items"}, "items"}})
		g.picked(item)
		tour(t, g, []stop{
			{"付款", []string{"返回", "payment"}, "page-bar"},
			{"收入", []string{"返回", "income"}, "salary"},
			{"轉帳", []string{"transfer"}, "to-cash"},
			{"支出類別", []string{"類別和標籤"}, "category-menu-food"},
			{"店家", []string{"merchants"}, "新增店家"},
			{"標籤", []string{"tags"}, "新增標籤"},
		})
	})
}

func TestReleaseBuildStripsAutomation(t *testing.T) {
	t.Parallel()
	dir, err := executableTempDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	binary, err := buildHeadlessApp(dir, "e2e mygo_noinspector")
	if err != nil {
		t.Fatal(err)
	}
	app := guitest.Start(t, guitest.LaunchOptions{Binary: binary})
	deadline := time.Now().Add(e2eWait)
	for {
		_, err := os.Stat(filepath.Join(app.DataDir, e2eLedger))
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("app 沒有開好帳本：%v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(app.SocketPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("正式版建出了 automation socket（%v）", err)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(app.Stderr(), "mygo_noinspector") {
		t.Errorf("stderr 沒有說明 automation 已拿掉：%q", app.Stderr())
	}
}
