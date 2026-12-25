package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

type lockableCreds struct {
	ksync.CredStore
	locked       bool
	loadedLocked int
}

func (c *lockableCreds) Load(env string) (ksync.Credentials, error) {
	if c.locked {
		c.loadedLocked++
		return ksync.Credentials{}, errors.New("keychain locked")
	}
	return c.CredStore.Load(env)
}

func (b *backend) paired() bool { return b.probeSync().pairing == pairingConfirmed }

func wantUnknownSync(t *testing.T, tt *appTester) {
	t.Helper()
	tap(t, tt, "設定")
	tt.Frame()
	wantTexts(t, tt, "同步狀態不明")
}

const brokenState = `{"synced_seq": 4, "synced_le`

func stateFileOf(a *app) string { return filepath.Join(a.dataDir, a.about.channel+".sync_state.json") }

func breakStateFile(t *testing.T, a *app) {
	t.Helper()
	if err := os.WriteFile(stateFileOf(a), []byte(brokenState), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rentRule() []rules.RecurringRule {
	return []rules.RecurringRule{{
		ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "房租", Amount: 1_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{1},
		StartDate: "2026-11-01", EndKind: rules.EndNever,
	}}
}

func lockablePairedApp(t *testing.T, creds ksync.Credentials, setup func(*app)) (*app, *appTester, *lockableCreds) {
	t.Helper()
	keys := &lockableCreds{CredStore: ksync.NewMemoryCredStore()}
	if err := keys.Save(creds); err != nil {
		t.Fatal(err)
	}
	a, tt := startedApp(t, func(a *app) {
		a.creds = keys
		setup(a)
	})
	return a, tt, keys
}

var unknownCauses = []struct {
	name    string
	breakIt func(t *testing.T, a *app, keys *lockableCreds)
	recover func(t *testing.T, a *app, keys *lockableCreds, healthy []byte)
}{
	{"狀態檔損壞", func(t *testing.T, a *app, _ *lockableCreds) { breakStateFile(t, a) },
		func(t *testing.T, a *app, _ *lockableCreds, healthy []byte) {
			if err := os.WriteFile(stateFileOf(a), healthy, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	{"憑證暫時讀不到", func(_ *testing.T, _ *app, keys *lockableCreds) { keys.locked = true },
		func(_ *testing.T, _ *app, keys *lockableCreds, _ []byte) { keys.locked = false }},
}

func TestSavingWorksAndStaysQuietWhileTheSyncStateIsUnknown(t *testing.T) {
	for _, c := range unknownCauses {
		t.Run(c.name, func(t *testing.T) {
			srv, creds := cloud(t)
			a, tt, keys := lockablePairedApp(t, creds, func(*app) {})
			recordLunch(t, a, tt)
			jobs(a).fire()
			jobs(a).drain()
			healthy, err := os.ReadFile(stateFileOf(a))
			if err != nil {
				t.Fatal(err)
			}
			requests := len(srv.Requests())
			c.breakIt(t, a, keys)

			for want := 2; want <= 3; want++ {
				recordLunch(t, a, tt)
				if n := liveCount(t, a); n != want {
					t.Fatalf("第 %d 次記帳後帳本有 %d 筆交易", want, n)
				}
				wantTexts(t, tt, "已儲存", "午餐")
				if w := jobs(a).waiting(); len(w) > 0 {
					t.Errorf("狀態不明時還排了上傳 %v", w)
				}
				noPrefixes(t, tt, "同步沒有完成", "讀不到這個月的帳", "本機已儲存，")
			}
			a.activate()
			a.flush()
			jobs(a).drain()
			tt.Frame()
			noPrefixes(t, tt, "同步沒有完成", "讀不到這個月的帳")
			if n := len(srv.Requests()); n != requests {
				t.Errorf("狀態不明時連了雲端 %d 次", n-requests)
			}
			openSyncPage(t, a, tt)
			wantTexts(t, tt, "狀態不明", "未知・金鑰 "+creds.KeyID, "解除配對")
			if raw, _ := os.ReadFile(stateFileOf(a)); c.name == "狀態檔損壞" && string(raw) != brokenState {
				t.Errorf("損壞的狀態檔變成 %q", raw)
			}

			c.recover(t, a, keys, healthy)
			a.activate()
			jobs(a).drain()
			tt.Frame()
			tt.Advance(settleTime)
			wantTexts(t, tt, "#000002・金鑰 "+creds.KeyID)
			noTexts(t, tt, "狀態不明", "待上傳變更")
			if n := liveCount(t, a); n != 3 {
				t.Errorf("恢復後帳本有 %d 筆交易，要維持 3 筆", n)
			}
		})
	}
}

func noPrefixes(t *testing.T, tt *appTester, prefixes ...string) {
	t.Helper()
	for _, p := range prefixes {
		if slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, p) }) {
			t.Errorf("有 %q 開頭的文字：texts %q", p, tt.Texts())
		}
	}
}

func TestPagesFollowTheLedgerWhileTheSyncStateIsUnknown(t *testing.T) {
	invest := func(id string, amount int64) rules.Change {
		return rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Transfer{Date: today, Item: "買進", FromAccountID: "esun", ToAccountID: "yuanta", Amount: amount}}
	}
	for _, page := range []struct {
		name          string
		open          []string
		before, after []string
	}{
		{"首頁", nil, []string{"$-100"}, []string{"$-150", "加點"}},
		{"統計", []string{"統計"}, []string{"總支出", "$100"}, []string{"總支出", "$150"}},
		{"預算", []string{"設定", "預算"}, []string{"已用 $100・預算 $1,000"}, []string{"已用 $150・預算 $1,000"}},
		{"盤點", []string{"帳戶", "現金", "盤點", "8", "0", "0"}, []string{"$-100", "$900"}, []string{"$-150", "$950", "$800"}},
		{"賣出", []string{"帳戶", "元大證券", "賣出", "1", "2", "0", "OK", "8", "0"}, []string{"賣出日的成本 $100"}, []string{"賣出日的成本 $150", "$120", "$80"}},
	} {
		for _, c := range unknownCauses {
			t.Run(page.name+"："+c.name, func(t *testing.T) {
				_, creds := cloud(t)
				s := accountSettings()
				s.Categories = append(s.Categories, rules.Category{ID: "invest", Kind: rules.KindIncome, Name: "投資"})
				s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.InvestGainLossID, CategoryID: "invest", Kind: rules.KindIncome, Name: "投資損益", Swatch: 10, IsSystem: true})
				a, tt, keys := lockablePairedApp(t, creds, func(a *app) {
					a.defaults = &s
					setOffline(a)
				})
				commitReadingChanges(t, a, spend("first", today, "lunch", "", 100_000), invest("buy-1", 100_000),
					rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000}})
				reloaded(a, tt)
				for _, step := range page.open {
					tap(t, tt, step)
					settleReads(a, tt)
				}
				wantTexts(t, tt, page.before...)

				c.breakIt(t, a, keys)
				commitReadingChanges(t, a, rules.NewTransaction{TxID: "second", CreatedAt: noon(), Entry: rules.Expense{
					Date: today, Item: "加點", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 50_000, Currency: "TWD",
				}}, invest("buy-2", 50_000))
				reloaded(a, tt)
				wantTexts(t, tt, page.after...)
				if page.open == nil {
					wantUnknownSync(t, tt)
				}
			})
		}
	}
}

func TestRecurringTransactionsFollowTheConfirmedPairing(t *testing.T) {
	for _, tc := range []struct {
		name           string
		paired         bool
		broken, locked bool
		want           int
	}{
		{"未配對", false, false, false, 1},
		{"未配對且狀態檔損壞", false, true, false, 1},
		{"未配對但憑證暫時讀不到", false, false, true, 0},
		{"已配對", true, false, false, 1},
		{"已配對且狀態檔損壞", true, true, false, 0},
		{"已配對但憑證暫時讀不到", true, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			keys := &lockableCreds{CredStore: ksync.NewMemoryCredStore(), locked: true}
			if tc.paired {
				if err := keys.Save(creds); err != nil {
					t.Fatal(err)
				}
			}
			a, tt := startedApp(t, func(a *app) {
				a.creds = keys
				a.defaults.RecurringRules = rentRule()
			})
			if n := liveCount(t, a); n != 0 {
				t.Fatalf("啟動時憑證讀不到，還是產生了 %d 筆定期交易", n)
			}
			keys.locked = tc.locked
			if tc.broken {
				breakStateFile(t, a)
			}
			a.activate()
			jobs(a).drain()
			tt.Frame()
			if n := liveCount(t, a); n != tc.want {
				t.Errorf("帳本有 %d 筆定期交易，要 %d 筆", n, tc.want)
			}
			if tc.want == 0 && len(srv.Requests()) > 0 {
				t.Errorf("狀態不明時連了雲端：%q", srv.Requests())
			}
			keys.locked = false
			_ = os.Remove(stateFileOf(a))
			a.activate()
			a.activate()
			jobs(a).drain()
			if n := liveCount(t, a); n != 1 {
				t.Errorf("恢復後帳本有 %d 筆定期交易，要 1 筆", n)
			}
		})
	}
}

func TestAColdStartWithUnreadableCredentialsDoesNotSayUnpaired(t *testing.T) {
	_, creds := cloud(t)
	a, tt, keys := lockablePairedApp(t, creds, func(a *app) { a.creds.(*lockableCreds).locked = true })
	recordLunch(t, a, tt)
	openSyncPage(t, a, tt)
	noExactTexts(t, tt, "未配對", "尚未配對雲端同步", "已同步")
	noPrefixes(t, tt, "還沒有上傳")
	wantTexts(t, tt, "狀態不明", "本機照常可以記帳，暫時無法同步。")
	assertCleanReactivity(t, tt.Tester)

	noTexts(t, tt, "立即同步", "歷史快照還原", "・金鑰 ")
	wantTexts(t, tt, "重試", "待上傳變更", "未知", "重新配對")

	tap(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "讀不到同步狀態，暫時無法同步")

	keys.locked = false
	tap(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "已完成同步", "已同步", "#000001・金鑰 "+creds.KeyID)
}

func TestAnUnpairedAppWithACorruptStateFileStillOffersPairing(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	breakStateFile(t, a)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	tap(t, tt, "設定")
	wantTexts(t, tt, "同步狀態不明")
	tap(t, tt, "同步與備份")
	wantTexts(t, tt, "尚未配對雲端同步", "狀態不明", "未知", "從剪貼簿貼上配對碼")

	if err := os.Remove(stateFileOf(a)); err != nil {
		t.Fatal(err)
	}
	tap(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "尚未配對雲端同步")
	noTexts(t, tt, "狀態不明", "重試", "已完成同步")
	assertCleanReactivity(t, tt.Tester)
}

func failingPuts(t *testing.T, srv *r2fake.Server, creds ksync.Credentials, fail func(w http.ResponseWriter, r *http.Request)) (ksync.Credentials, *bool) {
	t.Helper()
	failing := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failing && r.Method == http.MethodPut {
			fail(w, r)
			return
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	creds.Endpoint = proxy.URL
	return creds, &failing
}

func TestAFailedUploadKeepsTheSavedTransactionAndIsReportedSeparately(t *testing.T) {
	drop := func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	for _, tc := range []struct {
		name   string
		fail   func(t *testing.T, srv *r2fake.Server, a *app) http.HandlerFunc
		says   string
		stored int
	}{
		{"雲端回報錯誤", func(*testing.T, *r2fake.Server, *app) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "InternalError", http.StatusInternalServerError)
			}
		}, "本機已儲存，雲端沒有上傳：", 0},
		{"上傳途中斷線", func(*testing.T, *r2fake.Server, *app) http.HandlerFunc { return drop }, "本機已儲存，雲端上傳結果未確認：連不上雲端", 0},
		{"雲端收到後斷線", func(_ *testing.T, srv *r2fake.Server, _ *app) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				srv.Config.Handler.ServeHTTP(httptest.NewRecorder(), r)
				drop(w, r)
			}
		}, "本機已儲存，雲端上傳結果未確認：連不上雲端", 1},
		{"上傳後存不了同步狀態", func(t *testing.T, srv *r2fake.Server, a *app) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				_ = os.Remove(stateFileOf(a))
				if err := os.Mkdir(stateFileOf(a), 0o700); err != nil {
					t.Error(err)
				}
				srv.Config.Handler.ServeHTTP(w, r)
			}
		}, "本機已儲存，雲端上傳結果未確認：讀不到同步狀態", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			var fail http.HandlerFunc
			puts := 0
			creds, failing := failingPuts(t, srv, creds, func(w http.ResponseWriter, r *http.Request) { puts++; fail(w, r) })
			a, tt := pairedApp(t, creds)
			fail = tc.fail(t, srv, a)
			before := len(snapshots(srv))
			*failing = true

			recordLunch(t, a, tt)
			wantTexts(t, tt, "已儲存")
			jobs(a).fire()
			jobs(a).drain()
			tt.Frame()
			wantPrefix(t, tt, tc.says)
			noPrefixes(t, tt, "沒有存成")

			reloaded(a, tt)
			wantTexts(t, tt, "午餐")
			if n := liveCount(t, a); n != 1 {
				t.Errorf("上傳失敗後帳本有 %d 筆交易，要 1 筆", n)
			}
			if w := jobs(a).waiting(); puts != 1 || len(w) > 0 {
				t.Errorf("送了 %d 次上傳、還排著 %v，要只送 1 次", puts, w)
			}
			if n := len(snapshots(srv)); n != before+tc.stored {
				t.Errorf("雲端有 %d 份快照，要 %d 份", n, before+tc.stored)
			}
		})
	}
}

func TestAnUploadConfirmedAfterTheStateFileRecoversIsNotSentAgain(t *testing.T) {
	srv, creds := cloud(t)
	var a *app
	creds, failing := failingPuts(t, srv, creds, func(w http.ResponseWriter, r *http.Request) {
		_ = os.Remove(stateFileOf(a))
		_ = os.Mkdir(stateFileOf(a), 0o700)
		srv.Config.Handler.ServeHTTP(w, r)
	})
	a, tt := pairedApp(t, creds)
	*failing = true
	recordLunch(t, a, tt)
	jobs(a).fire()
	jobs(a).drain()
	*failing = false
	stored := len(snapshots(srv))
	wantUnknownSync(t, tt)

	if err := os.Remove(stateFileOf(a)); err != nil {
		t.Fatal(err)
	}
	a.activate()
	jobs(a).drain()
	tt.Frame()
	tap(t, tt, "同步與備份")
	wantTexts(t, tt, "#000001・金鑰 "+creds.KeyID)
	noTexts(t, tt, "狀態不明", "版本分歧", "待上傳變更")
	if n := len(snapshots(srv)); n != stored || liveCount(t, a) != 1 {
		t.Errorf("恢復後雲端 %d 份快照、帳本 %d 筆，要 %d 份與 1 筆", n, liveCount(t, a), stored)
	}
}
