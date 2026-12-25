package main

import (
	"errors"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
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

func (b *backend) paired() bool { return b.probeSync().pairing == screen.PairingConfirmed }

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

type unknownCause struct {
	name    string
	breakIt func(t *testing.T, a *app, keys *lockableCreds)
	recover func(t *testing.T, a *app, keys *lockableCreds, healthy []byte)
}

func forEachUnknownCause(t *testing.T, run func(t *testing.T, c unknownCause)) {
	t.Helper()
	for _, c := range unknownCauses {
		t.Run(c.name, func(t *testing.T) { run(t, c) })
	}
}

var unknownCauses = []unknownCause{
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
			a, tt, keys, healthy := syncedLunchApp(t, creds)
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

	noTexts(t, tt, "立即同步", "還原與憑證", "歷史快照還原", "重新配對", "解除配對", "尚未配對雲端同步", "・金鑰 ")
	wantTexts(t, tt, "重試", "已同步序號", "待上傳變更", "未知")

	tap(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "讀不到同步狀態，暫時無法同步")

	keys.locked = false
	tap(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "已完成同步")
	tt.Advance(settleTime)
	wantTexts(t, tt, "已同步", "#000001・金鑰 "+creds.KeyID, "還原與憑證", "歷史快照還原", "重新配對", "解除配對")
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

type flakyCloud struct {
	answer atomic.Pointer[http.HandlerFunc]
	puts   atomic.Int64
}

func (f *flakyCloud) answerWith(h http.HandlerFunc) { f.answer.Store(&h) }

func (f *flakyCloud) breakPuts(h http.HandlerFunc) {
	healthy := f.answer.Load()
	f.answerWith(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			h(w, r)
			return
		}
		(*healthy)(w, r)
	})
}

func behindFlakyCloud(t *testing.T, srv *r2fake.Server, creds ksync.Credentials) (*flakyCloud, ksync.Credentials) {
	t.Helper()
	f := &flakyCloud{}
	f.answerWith(srv.Config.Handler.ServeHTTP)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			f.puts.Add(1)
		}
		(*f.answer.Load())(w, r)
	}))
	t.Cleanup(proxy.Close)
	creds.Endpoint = proxy.URL
	return f, creds
}

func dropConnection(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func answerStatus(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, http.StatusText(code), code) }
}

func storeThenAnswer(srv *r2fake.Server, code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv.Config.Handler.ServeHTTP(httptest.NewRecorder(), r)
		answerStatus(code)(w, r)
	}
}

func storeThenDrop(srv *r2fake.Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv.Config.Handler.ServeHTTP(httptest.NewRecorder(), r)
		dropConnection(w, r)
	}
}

func storeWithoutState(t *testing.T, srv *r2fake.Server, stateFile string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = os.Remove(stateFile)
		if err := os.Mkdir(stateFile, 0o700); err != nil {
			t.Error(err)
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}
}

func TestAFailedUploadKeepsTheSavedTransactionAndIsReportedSeparately(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fail   func(t *testing.T, srv *r2fake.Server, a *app) http.HandlerFunc
		says   string
		stored int
	}{
		{"雲端拒絕這次上傳", func(*testing.T, *r2fake.Server, *app) http.HandlerFunc { return answerStatus(http.StatusBadRequest) },
			"本機已儲存，雲端沒有上傳：", 0},
		{"雲端收到後代理回報 502", func(_ *testing.T, srv *r2fake.Server, _ *app) http.HandlerFunc {
			return storeThenAnswer(srv, http.StatusBadGateway)
		}, "本機已儲存，雲端上傳結果未確認：", 1},
		{"上傳途中斷線", func(*testing.T, *r2fake.Server, *app) http.HandlerFunc { return dropConnection }, "本機已儲存，雲端上傳結果未確認：連不上雲端", 0},
		{"雲端收到後斷線", func(_ *testing.T, srv *r2fake.Server, _ *app) http.HandlerFunc { return storeThenDrop(srv) },
			"本機已儲存，雲端上傳結果未確認：連不上雲端", 1},
		{"上傳後存不了同步狀態", func(t *testing.T, srv *r2fake.Server, a *app) http.HandlerFunc {
			return storeWithoutState(t, srv, stateFileOf(a))
		}, "本機已儲存，雲端已上傳，但同步狀態未更新", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			f, creds := behindFlakyCloud(t, srv, creds)
			a, tt := pairedApp(t, creds)
			before := len(snapshots(srv))
			f.breakPuts(tc.fail(t, srv, a))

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
			if n, w := f.puts.Load(), jobs(a).waiting(); n != 1 || len(w) > 0 {
				t.Errorf("送了 %d 次上傳、還排著 %v，要只送 1 次", n, w)
			}
			if n := len(snapshots(srv)); n != before+tc.stored {
				t.Errorf("雲端有 %d 份快照，要 %d 份", n, before+tc.stored)
			}
		})
	}
}

func TestAnUploadConfirmedAfterTheStateFileRecoversIsNotSentAgain(t *testing.T) {
	srv, creds := cloud(t)
	f, creds := behindFlakyCloud(t, srv, creds)
	a, tt := pairedApp(t, creds)
	f.breakPuts(storeWithoutState(t, srv, stateFileOf(a)))
	recordLunch(t, a, tt)
	jobs(a).fire()
	jobs(a).drain()
	f.answerWith(srv.Config.Handler.ServeHTTP)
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

func TestAnUnconfirmedUploadIsNotSentAgainUntilASyncChecksTheCloud(t *testing.T) {
	afterSaving := func(a *app) { jobs(a).fire() }
	inFullSync := func(a *app) { a.stopPush(); a.syncNow() }
	lost := func(*r2fake.Server) http.HandlerFunc { return dropConnection }
	badGateway := func(*r2fake.Server) http.HandlerFunc { return answerStatus(http.StatusBadGateway) }
	landedBadGateway := func(srv *r2fake.Server) http.HandlerFunc { return storeThenAnswer(srv, http.StatusBadGateway) }
	for _, tc := range []struct {
		name     string
		landed   bool
		answer   func(srv *r2fake.Server) http.HandlerFunc
		uploadBy func(a *app)
	}{
		{"記帳後的上傳沒送達", false, lost, afterSaving},
		{"記帳後的上傳送達但沒收到回應", true, storeThenDrop, afterSaving},
		{"記帳後的上傳得到 502", false, badGateway, afterSaving},
		{"記帳後的上傳送達但得到 502", true, landedBadGateway, afterSaving},
		{"完整同步的上傳沒送達", false, lost, inFullSync},
		{"完整同步的上傳送達但沒收到回應", true, storeThenDrop, inFullSync},
		{"完整同步的上傳得到 502", false, badGateway, inFullSync},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			f, creds := behindFlakyCloud(t, srv, creds)
			a, tt := pairedApp(t, creds)
			recordLunch(t, a, tt)
			f.breakPuts(tc.answer(srv))
			tc.uploadBy(a)
			jobs(a).drain()
			tt.Frame()
			wantPrefix(t, tt, "本機已儲存，雲端上傳結果未確認：")
			f.answerWith(srv.Config.Handler.ServeHTTP)

			recordLunch(t, a, tt)
			if w := jobs(a).waiting(); len(w) > 0 {
				t.Errorf("上傳結果未確認時還排了上傳 %v", w)
			}
			a.pushNow()
			a.flush()
			recordLunch(t, a, tt)
			jobs(a).fire()
			jobs(a).drain()
			if n, live := f.puts.Load(), liveCount(t, a); n != 1 || live != 3 {
				t.Fatalf("上傳結果未確認時共送了 %d 次上傳、帳本 %d 筆，要 1 次與 3 筆", n, live)
			}

			before := len(srv.Requests())
			a.activate()
			jobs(a).drain()
			tt.Frame()
			tt.Advance(settleTime)
			after := srv.Requests()[before:]
			if len(after) == 0 || !strings.HasPrefix(after[0], "GET ") {
				t.Fatalf("回到前景後的請求是 %q，要先查雲端", after)
			}
			if tc.landed {
				if n := f.puts.Load(); n != 1 {
					t.Errorf("雲端已有這份快照時又送了上傳，共 %d 次", n)
				}
				wantTexts(t, tt, "雲端與本機版本分歧")
				return
			}
			if n, stored := f.puts.Load(), len(snapshots(srv)); n != 2 || stored != 1 {
				t.Errorf("查過雲端後共送了 %d 次、雲端 %d 份快照，要 2 次與 1 份", n, stored)
			}
			recordLunch(t, a, tt)
			jobs(a).fire()
			jobs(a).drain()
			if n := len(snapshots(srv)); n != 2 {
				t.Errorf("確認後再記帳，雲端有 %d 份快照，要恢復自動上傳成 2 份", n)
			}
		})
	}
}

func TestAnUploadQueuedBehindAnUnconfirmedOneIsNotSent(t *testing.T) {
	srv, creds := cloud(t)
	f, creds := behindFlakyCloud(t, srv, creds)
	a, tt := pairedApp(t, creds)
	recordLunch(t, a, tt)
	f.breakPuts(dropConnection)
	jobs(a).fire()
	a.pushNow()
	jobs(a).drain()
	if n := f.puts.Load(); n != 1 {
		t.Errorf("排在後面的上傳也送出了，共 %d 次", n)
	}
}

func TestAManualSyncKeepsTheUploadResultItReported(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail func(t *testing.T, srv *r2fake.Server, a *app) http.HandlerFunc
		says string
	}{
		{"結果未確認", func(*testing.T, *r2fake.Server, *app) http.HandlerFunc { return dropConnection }, "本機已儲存，雲端上傳結果未確認：連不上雲端"},
		{"已上傳但狀態未更新", func(t *testing.T, srv *r2fake.Server, a *app) http.HandlerFunc {
			return storeWithoutState(t, srv, stateFileOf(a))
		}, "本機已儲存，雲端已上傳，但同步狀態未更新"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			f, creds := behindFlakyCloud(t, srv, creds)
			a, tt := pairedApp(t, creds)
			recordLunch(t, a, tt)
			a.stopPush()
			openSyncPage(t, a, tt)
			f.breakPuts(tc.fail(t, srv, a))
			tap(t, tt, "立即同步")
			jobs(a).drain()
			tt.Frame()
			wantTexts(t, tt, tc.says)
			if n := liveCount(t, a); n != 1 {
				t.Errorf("同步上傳失敗後帳本有 %d 筆交易，要 1 筆", n)
			}
		})
	}
}

func TestAnUploadTimerSetBeforeTheStateWasLostNeverSkipsThePull(t *testing.T) {
	for _, c := range unknownCauses {
		t.Run(c.name, func(t *testing.T) {
			srv, creds := cloud(t)
			a, tt, keys, healthy := syncedLunchApp(t, creds)
			recordLunch(t, a, tt)
			if w := jobs(a).waiting(); len(w) != 1 {
				t.Fatalf("記帳後排了 %v，要排 1 次上傳", w)
			}
			c.breakIt(t, a, keys)
			reloaded(a, tt)
			if w := jobs(a).waiting(); len(w) > 0 {
				t.Errorf("狀態不明後還排著上傳 %v", w)
			}
			c.recover(t, a, keys, healthy)
			before := len(srv.Requests())
			jobs(a).fire()
			jobs(a).drain()
			if n := len(srv.Requests()); n != before {
				t.Errorf("舊的上傳排程在恢復後連了雲端 %d 次", n-before)
			}
		})
	}
}

func TestAQueuedUploadWaitsForAPullAfterTheStateRecovers(t *testing.T) {
	forEachUnknownCause(t, func(t *testing.T, c unknownCause) {
		srv, creds := cloud(t)
		a, tt, keys, healthy := syncedLunchApp(t, creds)
		recordLunch(t, a, tt)
		jobs(a).fire()
		c.breakIt(t, a, keys)
		a.reload()
		jobs(a).drainDB()
		tt.Frame()
		wantTexts(t, tt, unknownBanner)
		c.recover(t, a, keys, healthy)
		before := len(srv.Requests())
		if !jobs(a).stepKind(true) {
			t.Fatal("沒有排隊中的上傳")
		}
		if got := srv.Requests()[before:]; len(got) > 0 {
			t.Errorf("恢復後排隊中的上傳直接連了雲端：%q", got)
		}

		jobs(a).drain()
		tt.Frame()
		if got := srv.Requests()[before:]; len(got) == 0 || !strings.HasPrefix(got[0], "GET ") {
			t.Fatalf("恢復後的請求是 %q，要先查雲端", got)
		}
		if n := len(snapshots(srv)); n != 2 {
			t.Errorf("恢復後雲端有 %d 份快照，要補傳成 2 份", n)
		}
		noExactTexts(t, tt, unknownBanner)
	})
}

func TestAnUploadBlockedByAStateLossTheScreenNeverSawStillGetsSynced(t *testing.T) {
	srv, creds := cloud(t)
	a, tt, keys, _ := syncedLunchApp(t, creds)
	recordLunch(t, a, tt)
	keys.locked = true
	jobs(a).fire()
	if !jobs(a).stepKind(true) {
		t.Fatal("沒有排隊中的上傳")
	}
	keys.locked = false
	jobs(a).drain()
	tt.Frame()
	noExactTexts(t, tt, unknownBanner)
	if n := len(snapshots(srv)); n != 2 {
		t.Errorf("憑證短暫讀不到後雲端有 %d 份快照，要補傳成 2 份", n)
	}
}

func TestAnUploadDecidesWhatToSendAfterItsTurnComes(t *testing.T) {
	srv, creds := cloud(t)
	a, tt, _, _ := syncedLunchApp(t, creds)
	recordLunch(t, a, tt)
	requests := len(srv.Requests())
	type result struct {
		uploaded bool
		err      error
	}
	pushed := make(chan result, 1)
	if err := a.back.upload.confirmAndUnblock(func() error {
		go func() {
			uploaded, err := a.back.push(bg, ksync.PushOptions{})
			pushed <- result{uploaded, err}
		}()
		time.Sleep(100 * time.Millisecond)
		return a.back.coord.Unpair()
	}); err != nil {
		t.Fatal(err)
	}
	if got := <-pushed; got != (result{}) {
		t.Errorf("等待期間解除配對後，上傳得到 %+v，要安靜地不上傳", got)
	}
	if n := len(srv.Requests()); n != requests {
		t.Errorf("解除配對後還是連了雲端 %d 次", n-requests)
	}
}

type countingCreds struct {
	ksync.CredStore
	loads int
}

func (c *countingCreds) Load(env string) (ksync.Credentials, error) {
	c.loads++
	return c.CredStore.Load(env)
}

func TestAStandaloneSyncReadsTheCredentialsOnlyToCheckThePairing(t *testing.T) {
	keys := &countingCreds{CredStore: ksync.NewMemoryCredStore()}
	a, _ := startedApp(t, func(a *app) { a.creds = keys })
	keys.loads = 0
	a.syncNow()
	jobs(a).drain()
	if keys.loads != 2 {
		t.Errorf("單機模式同步讀了 %d 次憑證，要只在開始與結束各讀 1 次", keys.loads)
	}
}

func TestAnUploadThatGoesOfflineMidwayStillReportsItsResult(t *testing.T) {
	for _, tc := range []struct {
		name     string
		uploadBy func(t *testing.T, a *app, tt *appTester)
	}{
		{"記帳後的上傳", func(_ *testing.T, a *app, _ *appTester) { jobs(a).fire() }},
		{"切到背景的上傳", func(_ *testing.T, a *app, _ *appTester) { a.flush() }},
		{"手動同步", func(t *testing.T, a *app, tt *appTester) {
			a.stopPush()
			openSyncPage(t, a, tt)
			tap(t, tt, "立即同步")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			f, creds := behindFlakyCloud(t, srv, creds)
			a, tt := pairedApp(t, creds)
			recordLunch(t, a, tt)
			f.breakPuts(dropConnection)
			p := a.platform.(*fakePlatform)
			tc.uploadBy(t, a, tt)
			setOffline(a)
			haptics := len(p.haptics)
			jobs(a).drain()
			tt.Frame()
			wantTexts(t, tt, "本機已儲存，雲端上傳結果未確認：連不上雲端")
			if n := len(p.haptics); n != haptics {
				t.Errorf("上傳結果多了 %d 次觸覺回饋", n-haptics)
			}
		})
	}
}

func TestAnUploadStartedOfflineStaysQuiet(t *testing.T) {
	srv, creds := cloud(t)
	f, creds := behindFlakyCloud(t, srv, creds)
	a, tt := pairedApp(t, creds)
	recordLunch(t, a, tt)
	f.breakPuts(dropConnection)
	setOffline(a)
	jobs(a).fire()
	jobs(a).drain()
	tt.Frame()
	noPrefixes(t, tt, "本機已儲存，")
	if n := f.puts.Load(); n != 0 {
		t.Errorf("離線時送了 %d 次上傳，要 0 次", n)
	}
	f.answerWith(srv.Config.Handler.ServeHTTP)
	a.networkChanged(true)
	jobs(a).drain()
	if n := len(snapshots(srv)); n != 1 {
		t.Errorf("連網後雲端有 %d 份快照，要補傳成 1 份", n)
	}
}

func TestAnOlderSyncReadingDoesNotHideANewerUnknownState(t *testing.T) {
	_, creds := cloud(t)
	a, tt, _, _ := syncedLunchApp(t, creds)
	older := a.back.readSync(bg, &a.state)
	breakStateFile(t, a)
	reloaded(a, tt)
	wantTexts(t, tt, unknownBanner)
	a.applySync(older)
	jobs(a).drainDB()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, unknownBanner)
}

func TestAReadableStateClearsThePromptEvenWhenTheLedgerVersionCannotBeRead(t *testing.T) {
	_, creds := cloud(t)
	a, tt, _, healthy := syncedLunchApp(t, creds)
	breakStateFile(t, a)
	reloaded(a, tt)
	openSyncPage(t, a, tt)
	if err := os.WriteFile(stateFileOf(a), healthy, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.back.store.Close(); err != nil {
		t.Fatal(err)
	}
	retrySync(t, a, tt)
	noPrefixes(t, tt, "讀不到同步狀態，")
	wantPrefix(t, tt, "同步沒有完成：")
	tt.Advance(settleTime)
	noExactTexts(t, tt, unknownBanner, "狀態不明", "已同步")
	wantTexts(t, tt, "#000001・金鑰 "+creds.KeyID, "待上傳未知", "待上傳變更", "未知")
}

func TestASyncReadingFromBeforeASameVersionRestoreIsIgnored(t *testing.T) {
	_, creds := cloud(t)
	a, tt, _, _ := syncedLunchApp(t, creds)
	recordLunch(t, a, tt)
	a.stopPush()
	stale := a.back.readSync(bg, &a.state)
	swapSnapshot(t, a, tt, 0, spend("restored", today, "lunch", "", 20_000))
	reloaded(a, tt)
	openSyncPage(t, a, tt)
	tt.Advance(settleTime)
	before := tt.Texts()
	stale.seq = a.state.BeginSyncRead()
	stale.sync.state.SyncedLedgerVersion = 0
	a.applySync(stale)
	tt.Advance(settleTime)
	if got := tt.Texts(); !slices.Equal(got, before) {
		t.Errorf("還原前的讀取改變了同步頁：%q，要維持 %q", got, before)
	}
}

func TestRetryingAsAConfirmedStandaloneAppRecordsDueRecurringWhileTheStateFileIsCorrupt(t *testing.T) {
	keys := &lockableCreds{CredStore: ksync.NewMemoryCredStore(), locked: true}
	a, tt := startedApp(t, func(a *app) {
		a.creds = keys
		a.defaults.RecurringRules = rentRule()
	})
	breakStateFile(t, a)
	openSyncPage(t, a, tt)
	retrySync(t, a, tt)
	if n := liveCount(t, a); n != 0 {
		t.Fatalf("憑證讀不到時重試產生了 %d 筆定期交易", n)
	}
	keys.locked = false
	for range 2 {
		retrySync(t, a, tt)
		wantTexts(t, tt, "讀不到同步狀態，暫時無法同步")
		tt.Advance(settleTime)
		wantTexts(t, tt, unknownBanner, "尚未配對雲端同步", "狀態不明", "重試")
		if n := liveCount(t, a); n != 1 {
			t.Errorf("確認未配對後重試，帳本有 %d 筆定期交易，要 1 筆", n)
		}
	}
	if got := stateBytes(t, a); string(got) != brokenState {
		t.Errorf("損壞的狀態檔變成 %q", got)
	}
}

func TestTheUnpairedMainButtonSwapsInItsOwnSlot(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	breakStateFile(t, a)
	reloaded(a, tt)
	openSyncPage(t, a, tt)
	tt.Advance(settleTime)
	slot := access(t, tt, "重試").Bounds
	if err := os.Remove(stateFileOf(a)); err != nil {
		t.Fatal(err)
	}
	retrySync(t, a, tt)
	tt.Advance(settleTime)
	noButtons(t, tt, "重試")
	if got := access(t, tt, "掃描 QR code 配對").Bounds; got != slot {
		t.Errorf("主按鈕從 %v 換到 %v，要留在同一個位置", slot, got)
	}
}

func TestConfirmingThePairingOnlySwapsTheMainButton(t *testing.T) {
	_, creds := cloud(t)
	a, tt, keys := lockablePairedApp(t, creds, func(a *app) { a.creds.(*lockableCreds).locked = true })
	openSyncPage(t, a, tt)
	tt.Advance(settleTime)
	title, ok := tt.Find("Cloudflare R2 加密同步")
	if !ok {
		t.Fatalf("沒有同步狀態區塊：texts %q", tt.Texts())
	}
	at := func(img *image.RGBA, x, y float32) color.RGBA {
		sc := float32(img.Bounds().Dx()) / 402
		return img.RGBAAt(int(x*sc), int(y*sc))
	}
	keys.locked = false
	tap(t, tt, "重試")
	jobs(a).drainDB()
	tt.Frame()
	tt.Advance(75 * time.Millisecond)
	mid := tt.Image()
	jobs(a).drain()
	tt.Advance(settleTime)
	wantTexts(t, tt, "立即同步", "解除配對")
	end := tt.Image()
	if was, got := at(mid, pageX+6, title.Y), at(end, pageX+6, title.Y); was != got {
		t.Errorf("確認配對時同步狀態區塊也重新淡入：途中 %v、結束 %v", was, got)
	}
	button := access(t, tt, "立即同步").Bounds
	x, y := button.X+button.H/2, button.Y+6
	if was, got := at(mid, x, y), at(end, x, y); was == got {
		t.Errorf("主按鈕途中的顏色 %v 和結束時相同，要淡出再淡入", got)
	}
}
