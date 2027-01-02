package simsmoke

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/internal/guitest"
)

const (
	smokeWait      = 15 * time.Second
	settleLimit    = 3 * time.Second
	simDialTimeout = 2 * time.Minute
)

type driver struct {
	t *testing.T
	*guitest.Client
}

func (g driver) must(err error) {
	g.t.Helper()
	if err != nil {
		g.t.Fatal(err)
	}
}

func (g driver) press(keys ...string) {
	g.t.Helper()
	for _, key := range keys {
		g.must(g.WaitKey(smokeWait, key))
		g.must(g.Press(key))
	}
}

func (g driver) see(keys ...string) {
	g.t.Helper()
	for _, key := range keys {
		g.must(g.WaitKey(smokeWait, key))
	}
}

func (g driver) read(texts ...string) {
	g.t.Helper()
	for _, text := range texts {
		g.must(g.WaitText(smokeWait, text))
	}
}

func (g driver) noDuplicateKeys(screen, see string) {
	g.t.Helper()
	var dup map[string]int
	if err := g.WaitUntil(settleLimit, "「"+screen+"」轉場後有 "+see+"、沒有重複的 key", func(nodes []guitest.Node) bool {
		dup = guitest.DuplicateKeys(nodes)
		return len(nodes) > 0 && guitest.HasKey(nodes, see) && len(dup) == 0
	}); err != nil {
		g.t.Errorf("重複的 key %v：%v", dup, err)
	}
}

func (g driver) find(desc string, match func(guitest.Node) bool) guitest.Node {
	g.t.Helper()
	var found guitest.Node
	g.must(g.WaitUntil(smokeWait, desc, func(nodes []guitest.Node) bool {
		i := slices.IndexFunc(nodes, match)
		if i >= 0 {
			found = nodes[i]
		}
		return i >= 0
	}))
	return found
}

func (g driver) readIn(key, text string) {
	g.t.Helper()
	g.must(g.WaitUntil(smokeWait, key+" 顯示 "+text, func(nodes []guitest.Node) bool {
		row, ok := guitest.FindKey(nodes, key)
		return ok && guitest.HasText(guitest.Within(nodes, row.ID), text)
	}))
}

func (g driver) visibleWindow() int {
	g.t.Helper()
	deadline := time.Now().Add(smokeWait)
	for {
		windows, err := g.Windows()
		g.must(err)
		if i := slices.IndexFunc(windows, func(w guitest.WindowInfo) bool { return w.Kind == "content" && w.Visible }); i >= 0 {
			return windows[i].ID
		}
		if time.Now().After(deadline) {
			g.t.Fatalf("%v 內沒有看得見的視窗：%+v", smokeWait, windows)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSimulatorSmoke(t *testing.T) {
	sock := os.Getenv("KURAMAI_SIM_SOCKET")
	if sock == "" {
		t.Skip("KURAMAI_SIM_SOCKET 未設定")
	}
	client, err := guitest.DialTimeout(sock, simDialTimeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	client.SetTouch(true)
	g := driver{t, client}
	shotSaved := false
	shoot := func() {
		if shotSaved {
			return
		}
		path := os.Getenv("KURAMAI_SIM_SCREENSHOT")
		if path == "" {
			return
		}
		shot, err := g.Capture()
		if err == nil {
			err = os.WriteFile(path, shot, 0o600)
		}
		if err != nil {
			t.Error(err)
			return
		}
		shotSaved = true
	}
	t.Cleanup(shoot)

	g.SetWindow(g.visibleWindow())
	g.must(g.WaitUntil(smokeWait, "帳本載入完成", func(nodes []guitest.Node) bool {
		return guitest.HasKey(nodes, "tab-home") && !guitest.HasKey(nodes, "skeleton")
	}))
	g.noDuplicateKeys("首頁", "tab-home")
	for _, tab := range []string{"tab-stats", "tab-accounts", "tab-settings", "tab-home"} {
		g.must(g.Tap(tab))
		g.must(g.WaitUntil(smokeWait, "切換到 "+tab, func(nodes []guitest.Node) bool {
			n, ok := guitest.FindKey(nodes, tab)
			return ok && n.Is("checked")
		}))
		g.noDuplicateKeys(tab, tab)
	}

	accName := "現金 " + time.Now().Format("20060102-150405")
	g.press("tab-accounts", "新增付款帳戶")
	g.see("account-form")
	g.must(g.Fill("field-名稱", accName))
	g.press("新增")
	g.must(g.WaitGone(smokeWait, "account-form"))
	g.read(accName)

	account := guitest.KeyString(g.find("帳戶「"+accName+"」的列", func(n guitest.Node) bool {
		return strings.HasPrefix(n.Label, accName) && strings.HasPrefix(guitest.KeyString(n.Key), "account-")
	}).Key)
	g.press("tab-entry", "lunch", "calc-1", "calc-2", "calc-0", "payment", strings.TrimPrefix(account, "account-"), "entry-save")
	g.must(g.WaitGone(smokeWait, "entry-layer"))

	g.press("tab-accounts", account)
	for _, text := range []string{accName, "$-120", "午餐"} {
		g.readIn("account-page", text)
	}
	g.must(g.Idle(smokeWait))
	g.noDuplicateKeys("記帳後的帳戶頁", "account-page")
	shoot()
	g.press("返回", "tab-home")
	g.must(g.WaitGone(smokeWait, "account-page"))
}
