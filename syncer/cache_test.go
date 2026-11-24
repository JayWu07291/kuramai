package syncer_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/syncer"
)

const november = "2026-11"

func TestAMonthReadOnceComesFromTheCacheOffline(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	if _, err := newSync(t, f, dir).ReadMonth(t.Context(), november); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()

	reopened := newSync(t, f, dir)
	m, ok := reopened.CachedMonth(november)
	if !ok {
		t.Fatal("讀過的月份不在快取中")
	}
	if len(m.Transactions) != 1 || m.Transactions[0].Item != "午餐" {
		t.Errorf("交易 %+v", m.Transactions)
	}
	if len(m.Summary) != 2 || m.Summary[0].Amount != 180_000 {
		t.Errorf("月彙總 %+v", m.Summary)
	}
	if len(m.Settings.Subcategories) == 0 || len(m.Settings.PaymentAccounts) == 0 || len(m.Settings.Merchants) == 0 {
		t.Errorf("設定 %+v", m.Settings)
	}
	if _, ok := reopened.CachedMonth("2026-10"); ok {
		t.Error("沒讀過的月份在快取中")
	}
}

func readMonth(t *testing.T, s *syncer.Sync, month string) syncer.Month {
	t.Helper()
	m, err := s.ReadMonth(t.Context(), month)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func readAccounts(t *testing.T, s *syncer.Sync) syncer.Accounts {
	t.Helper()
	a, err := s.ReadAccounts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func wantPaths(t *testing.T, f *fakeAPI, want ...string) {
	t.Helper()
	if got := f.takePaths(); !slices.Equal(got, want) {
		t.Errorf("讀了 %v，要 %v", got, want)
	}
}

var homePaths = []string{"/api/categories", "/api/merchants", "/api/monthly-summary", "/api/payment-accounts", "/api/transactions"}

func TestOpeningAScreenAgainAtTheSameLedgerVersionReadsOnlyItsFirstEndpoint(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	f.takePaths()

	readMonth(t, s, november)
	wantPaths(t, f, "/api/transactions")
}

func TestAReopenedAppReadsTheWholeScreenEvenAtTheSameLedgerVersion(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	readMonth(t, newSync(t, f, dir), november)
	f.takePaths()

	readMonth(t, newSync(t, f, dir), november)
	wantPaths(t, f, homePaths...)
}

func TestExpiringTheCacheReadsTheWholeScreenButStillShowsItFirst(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	f.takePaths()

	s.ExpireCache()
	if _, ok := s.CachedMonth(november); !ok {
		t.Error("過期的快取沒有先顯示")
	}
	readMonth(t, s, november)
	wantPaths(t, f, homePaths...)
}

func TestALedgerRebuiltToTheVersionOfAnotherCacheDeletesTheCache(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	f.setVersion(24)
	readMonth(t, s, "2026-10")
	f.setVersion(25)
	readMonth(t, s, november)
	f.takePaths()

	f.setVersion(24)
	readMonth(t, s, "2026-10")
	wantPaths(t, f, homePaths...)
	if _, ok := s.CachedMonth(november); ok {
		t.Error("帳本重建後還有舊帳本的月份")
	}
}

func TestAReadCutOffHalfwayLeavesTheCachedScreenWhole(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readMonth(t, s, november)
	before := cacheFiles(t, dir)

	f.setVersion(9)
	f.breakEndpoint("/api/categories")
	if _, err := s.ReadMonth(t.Context(), november); err == nil {
		t.Fatal("端點回 500 時讀取成功")
	}
	if after := cacheFiles(t, dir); !maps.Equal(before, after) {
		t.Errorf("中斷的讀取改了快取：\n%v\n%v", before, after)
	}
}

func cacheFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[f] = string(b)
	}
	return out
}

func TestABrokenCacheFileIsReadAgain(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readMonth(t, s, november)
	overwrite(t, dir, "merchants", `{"led`)
	f.takePaths()

	if _, ok := s.CachedMonth(november); ok {
		t.Error("讀了壞掉的快取")
	}
	readMonth(t, s, november)
	wantPaths(t, f, "/api/merchants", "/api/transactions")
	if _, ok := s.CachedMonth(november); !ok {
		t.Error("重讀後沒有快取")
	}
}

func overwrite(t *testing.T, dir, endpoint, content string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*", "*"+endpoint+"*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("%s 的快取檔案 %v（%v）", endpoint, files, err)
	}
	if err := os.WriteFile(files[0], []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAReadThatMeetsAnotherCacheFormatIsCached(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readAccounts(t, s)
	overwrite(t, dir, "payment-accounts", `{"format":0,"ledgerVersion":8,"body":{}}`)

	readMonth(t, s, november)
	if _, ok := s.CachedMonth(november); !ok {
		t.Error("讀取遇到舊格式後，沒有寫進快取")
	}
}

func TestANewerLedgerVersionMakesTheOtherCachesStale(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	readAccounts(t, s)
	f.takePaths()

	f.setVersion(9)
	readAccounts(t, s)
	wantPaths(t, f, "/api/balances", "/api/payment-accounts", "/api/transactions-by-id")

	readMonth(t, s, november)
	wantPaths(t, f, "/api/categories", "/api/merchants", "/api/monthly-summary", "/api/transactions")
}

func TestAStaleCacheIsStillShownBeforeItIsReadAgain(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	f.setVersion(9)
	readAccounts(t, s)

	if _, ok := s.CachedMonth(november); !ok {
		t.Error("過期的快取沒有先顯示")
	}
}

func TestACommitDuringAReadMakesItReadAgainUntilOneLedgerVersion(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	f.onRequest(func(path string) {
		if path == "/api/merchants" {
			f.setVersion(9)
		}
	})
	readMonth(t, s, november)
	f.takePaths()

	readMonth(t, s, november)
	wantPaths(t, f, "/api/transactions")
}

func TestALedgerRebuiltWithSmallerVersionsMakesTheOtherCachesStale(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	f.setVersion(500)
	readMonth(t, s, november)
	f.takePaths()

	f.setVersion(23)
	readMonth(t, s, november)
	wantPaths(t, f, "/api/categories", "/api/merchants", "/api/monthly-summary", "/api/payment-accounts", "/api/transactions")
}

func TestClearingTheCacheLeavesNoCache(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readMonth(t, s, november)
	readAccounts(t, s)

	if err := s.ClearCache(); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]*syncer.Sync{"同一次執行": s, "重開後": newSync(t, f, dir)} {
		if _, ok := s.CachedMonth(november); ok {
			t.Errorf("%s：還有月份的快取", name)
		}
		if _, ok := s.CachedAccounts(); ok {
			t.Errorf("%s：還有帳戶的快取", name)
		}
	}
	if files, err := filepath.Glob(filepath.Join(dir, "*", "*")); err != nil || len(files) > 0 {
		t.Errorf("清除後還有檔案 %v（%v）", files, err)
	}
}

func TestAReadThatEndsAfterClearingTheCacheIsNotCached(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	f.onRequest(func(path string) {
		if path == "/api/merchants" {
			if err := s.ClearCache(); err != nil {
				t.Error(err)
			}
		}
	})
	readMonth(t, s, november)
	if _, ok := s.CachedMonth(november); ok {
		t.Error("清除快取之前送出的讀取寫進了快取")
	}
	f.onRequest(nil)
	f.takePaths()
	readMonth(t, s, november)
	wantPaths(t, f, "/api/categories", "/api/merchants", "/api/monthly-summary", "/api/payment-accounts", "/api/transactions")
}

func TestACacheOfAnotherFormatIsDeletedWhole(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readMonth(t, s, november)
	readAccounts(t, s)
	overwrite(t, dir, "balances", `{"format":0,"ledgerVersion":8,"body":{}}`)

	reopened := newSync(t, f, dir)
	if _, ok := reopened.CachedAccounts(); ok {
		t.Error("讀了舊格式的快取")
	}
	if _, ok := reopened.CachedMonth(november); ok {
		t.Error("遇到舊格式時沒有刪除整個資料夾")
	}
}

func TestACacheWrittenBeforeThousandthUnitsIsDeletedWhole(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readMonth(t, s, november)
	readAccounts(t, s)
	overwrite(t, dir, "balances", `{"format":1,"ledgerVersion":8,"body":{"ledgerVersion":8,"balances":[]}}`)

	reopened := newSync(t, f, dir)
	if _, ok := reopened.CachedAccounts(); ok {
		t.Error("讀了金額是舊單位的快取")
	}
	if _, ok := reopened.CachedMonth(november); ok {
		t.Error("遇到金額是舊單位的快取時沒有刪除整個資料夾")
	}
}

func TestReadsForCalculationAreNotCached(t *testing.T) {
	reads := map[string]func(s *syncer.Sync) (syncer.Read, error){
		"幣別":  func(s *syncer.Sync) (syncer.Read, error) { return s.FxTransactions(t.Context(), "JPY") },
		"帳戶":  func(s *syncer.Sync) (syncer.Read, error) { return s.AccountTransactions(t.Context(), "cash") },
		"交易":  func(s *syncer.Sync) (syncer.Read, error) { return s.TransactionsByID(t.Context(), []string{"a", "b"}) },
		"待補算": func(s *syncer.Sync) (syncer.Read, error) { return s.EstimateTransactions(t.Context()) },
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			f, dir := newFakeAPI(t), t.TempDir()
			r, err := read(newSync(t, f, dir))
			if err != nil {
				t.Fatal(err)
			}
			if r.LedgerVersion != 8 || len(r.Transactions) == 0 {
				t.Errorf("讀到 %+v", r)
			}
			if files, err := filepath.Glob(filepath.Join(dir, "*", "*")); err != nil || len(files) > 0 {
				t.Errorf("寫進了快取 %v（%v）", files, err)
			}
		})
	}
}

func TestTwoReadsAcrossACommitLeaveOneLedgerVersionInTheCache(t *testing.T) {
	for range 20 {
		f, dir := newFakeAPI(t), t.TempDir()
		s := newSync(t, f, dir)
		readMonth(t, s, november)
		s.ExpireCache()
		committed := false
		f.onRequest(func(path string) {
			if path == "/api/categories" && !committed {
				committed = true
				f.setVersion(9)
				readAccounts(t, s)
			}
		})
		readMonth(t, s, november)
		for file, content := range cacheFiles(t, dir) {
			if !strings.Contains(content, `"ledgerVersion":9,"body"`) {
				t.Fatalf("%s 不是版本 9", file)
			}
		}
	}
}

func TestALedgerRebuiltWhileTheAppWasClosedDeletesTheCache(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	f.setVersion(500)
	readMonth(t, newSync(t, f, dir), "2026-10")

	f.setVersion(23)
	s := newSync(t, f, dir)
	readMonth(t, s, november)
	if _, ok := s.CachedMonth("2026-10"); ok {
		t.Error("還有舊帳本的月份")
	}
	if _, ok := s.CachedMonth(november); !ok {
		t.Error("新帳本的月份沒有寫進快取")
	}
}

func TestAReadStartedBeforeTheCacheExpiredDoesNotCountAsRead(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	f.onRequest(func(path string) {
		if path == "/api/merchants" {
			s.ExpireCache()
		}
	})
	readMonth(t, s, november)
	f.onRequest(nil)
	f.takePaths()

	readMonth(t, s, november)
	wantPaths(t, f, homePaths...)
}

func TestReadingTheWholeScreenSendsItsEndpointsTogether(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	var arrived sync.WaitGroup
	arrived.Add(len(homePaths))
	all := make(chan struct{})
	go func() { arrived.Wait(); close(all) }()
	f.onRequest(func(path string) {
		arrived.Done()
		select {
		case <-all:
		case <-time.After(2 * time.Second):
			t.Errorf("%s 等不到其他端點的請求", path)
		}
	})
	readMonth(t, s, november)
	wantPaths(t, f, homePaths...)
}

func TestReadingAStaleScreenSendsItsStaleEndpointsTogether(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	f.takePaths()
	f.setVersion(9)
	var arrived sync.WaitGroup
	arrived.Add(len(homePaths) - 1)
	all := make(chan struct{})
	go func() { arrived.Wait(); close(all) }()
	f.onRequest(func(path string) {
		if path == "/api/transactions" {
			return
		}
		arrived.Done()
		select {
		case <-all:
		case <-time.After(2 * time.Second):
			t.Errorf("%s 等不到其他端點的請求", path)
		}
	})
	readMonth(t, s, november)
	wantPaths(t, f, homePaths...)
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAFailedEndpointDoesNotCancelTheOthers(t *testing.T) {
	f := newFakeAPI(t)
	f.breakEndpoint("/api/merchants")
	f.onRequest(func(string) { time.Sleep(100 * time.Millisecond) })
	var answered, canceled atomic.Int32
	s := syncer.New(syncer.Config{
		BaseURL: f.srv.URL,
		HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			res, err := http.DefaultTransport.RoundTrip(r)
			if errors.Is(err, context.Canceled) {
				canceled.Add(1)
			}
			answered.Add(1)
			return res, err
		})},
		CacheDir: t.TempDir(),
		Now:      time.Now,
	})
	if _, err := s.ReadMonth(t.Context(), november); err == nil {
		t.Fatal("端點回 500 時讀取成功")
	}
	if answered.Load() != int32(len(homePaths)) || canceled.Load() != 0 {
		t.Errorf("%d 個請求結束，%d 個被取消：進行中的 token 更新也會被取消", answered.Load(), canceled.Load())
	}
}

func TestAReadWithAnyRejectedEndpointReportsLoginRequired(t *testing.T) {
	f := newFakeAPI(t)
	s := syncer.New(syncer.Config{
		BaseURL: f.srv.URL,
		HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/merchants" {
				time.Sleep(50 * time.Millisecond)
				return nil, auth.ErrLoginRequired
			}
			return nil, errors.New("連線中斷")
		})},
		CacheDir: t.TempDir(),
		Now:      time.Now,
	})
	if _, err := s.ReadMonth(t.Context(), november); !syncer.IsLoginRequired(err) {
		t.Errorf("回報 %v", err)
	}
}
