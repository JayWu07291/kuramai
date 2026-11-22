package syncer_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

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
	if len(m.Summary) != 2 || m.Summary[0].Amount != 180 {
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

func TestOpeningAScreenAgainAtTheSameLedgerVersionReadsOnlyItsFirstEndpoint(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	readMonth(t, newSync(t, f, dir), november)
	f.takePaths()

	reopened := newSync(t, f, dir)
	readMonth(t, reopened, november)
	wantPaths(t, f, "/api/transactions")
}

func TestANewerLedgerVersionMakesTheOtherCachesStale(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	readAccounts(t, s)
	f.takePaths()

	f.setVersion(9)
	readAccounts(t, s)
	wantPaths(t, f, "/api/balances", "/api/payment-accounts")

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
	files, err := filepath.Glob(filepath.Join(dir, "*", "*balances*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("餘額的快取檔案 %v（%v）", files, err)
	}
	if err := os.WriteFile(files[0], []byte(`{"format":0,"ledgerVersion":8,"body":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	reopened := newSync(t, f, dir)
	if _, ok := reopened.CachedAccounts(); ok {
		t.Error("讀了舊格式的快取")
	}
	if _, ok := reopened.CachedMonth(november); ok {
		t.Error("遇到舊格式時沒有刪除整個資料夾")
	}
}

func TestABrokenCacheFileIsReadAgain(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	readMonth(t, newSync(t, f, dir), november)
	files, err := filepath.Glob(filepath.Join(dir, "*", "*merchants*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("店家的快取檔案 %v（%v）", files, err)
	}
	if err := os.WriteFile(files[0], []byte(`{"led`), 0o600); err != nil {
		t.Fatal(err)
	}
	f.takePaths()

	s := newSync(t, f, dir)
	readMonth(t, s, november)
	wantPaths(t, f, "/api/merchants", "/api/transactions")
	if _, ok := s.CachedMonth(november); !ok {
		t.Error("重讀後沒有快取")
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
