package syncer_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func fxAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := newFakeAPI(t)
	f.addFxAccount()
	return f
}

var jpyPool = rules.FxPool{Balance: 49_000_000, Cost: 14_210_000}

func TestReadAccountsGivesTheFxCostOfEachForeignCurrency(t *testing.T) {
	acc := readAccounts(t, newSync(t, fxAPI(t), t.TempDir()))
	if got, ok := acc.FxPools["JPY"]; !ok || got != jpyPool {
		t.Errorf("JPY 的池 %+v（%v），要 %+v", got, ok, jpyPool)
	}
}

func TestFxCostsAreNotCalculatedAgainAtTheSameLedgerVersion(t *testing.T) {
	f := fxAPI(t)
	s := newSync(t, f, t.TempDir())
	readAccounts(t, s)
	f.takePaths()
	readAccounts(t, s)
	wantPaths(t, f, "/api/balances")
}

func TestACommitFromAnotherDeviceCalculatesTheFxCostsAgain(t *testing.T) {
	f := fxAPI(t)
	s := newSync(t, f, t.TempDir())
	readAccounts(t, s)
	f.takePaths()
	f.setVersion(9)
	if acc := readAccounts(t, s); acc.FxPools["JPY"] != jpyPool {
		t.Errorf("JPY 的池 %+v", acc.FxPools)
	}
	wantPaths(t, f, "/api/balances", "/api/categories", "/api/fx-transactions", "/api/merchants", "/api/payment-accounts", "/api/tags", "/api/transactions-by-id")
}

func TestFxCostsAndBalancesComeFromOneLedgerVersion(t *testing.T) {
	f, dir := fxAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	committed := false
	f.onRequest(func(path string) {
		if path == "/api/fx-transactions" && !committed {
			committed = true
			f.setVersion(9)
		}
	})
	acc := readAccounts(t, s)
	if acc.LedgerVersion != 9 || acc.FxPools["JPY"] != jpyPool {
		t.Errorf("版本 %d，池 %+v", acc.LedgerVersion, acc.FxPools)
	}
	if got := f.takePaths(); countOf(got, "/api/fx-transactions") != 2 || countOf(got, "/api/balances") != 2 {
		t.Errorf("讀了 %v，要讀 2 次餘額和 2 次幣別的交易", got)
	}
	if cached, _ := newSync(t, f, dir).CachedAccounts(); cached.LedgerVersion != 9 {
		t.Errorf("快取的版本 %d", cached.LedgerVersion)
	}
}

func countOf(paths []string, path string) int {
	n := 0
	for _, p := range paths {
		if p == path {
			n++
		}
	}
	return n
}

func TestFxCostsComeFromTheCacheOffline(t *testing.T) {
	f, dir := fxAPI(t), t.TempDir()
	readAccounts(t, newSync(t, f, dir))
	f.srv.Close()
	acc, ok := newSync(t, f, dir).CachedAccounts()
	if !ok || acc.FxPools["JPY"] != jpyPool {
		t.Errorf("快取的池 %+v（%v）", acc.FxPools, ok)
	}
}

func TestAnAccountsCacheWithoutCalculatedFxCostsHasNoPools(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	readAccounts(t, newSync(t, f, dir))
	if acc, ok := newSync(t, f, dir).CachedAccounts(); !ok || acc.FxPools != nil {
		t.Errorf("快取的池 %+v（%v）", acc.FxPools, ok)
	}
}

func TestASentForeignPaymentMovesTheCachedFxCosts(t *testing.T) {
	f, dir := fxAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readAccounts(t, s)
	send(t, s, rules.Expense{
		Date: "2026-11-12", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", PaymentMethod: rules.MethodCash,
		Amount: 4_900_000, Currency: "JPY",
	})
	want := rules.FxPool{Balance: 44_100_000, Cost: 12_789_000}
	if acc, _ := newSync(t, f, dir).CachedAccounts(); acc.LedgerVersion != 9 || acc.FxPools["JPY"] != want {
		t.Errorf("版本 %d，池 %+v，要 %+v", acc.LedgerVersion, acc.FxPools, want)
	}
	f.takePaths()
	readAccounts(t, s)
	wantPaths(t, f, "/api/balances")
}

func TestCachedFxCostsOfAnotherLedgerVersionThanTheBalancesAreNotGiven(t *testing.T) {
	f, dir := fxAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readAccounts(t, s)
	f.setVersion(9)
	f.breakEndpoint("/api/fx-transactions")
	if _, err := s.ReadAccounts(t.Context()); err == nil {
		t.Fatal("幣別的交易讀不到時沒有回錯誤")
	}
	acc, ok := newSync(t, f, dir).CachedAccounts()
	if !ok || acc.LedgerVersion != 9 || acc.FxPools != nil {
		t.Errorf("快取的餘額是版本 %d，池 %+v（%v）", acc.LedgerVersion, acc.FxPools, ok)
	}
}
