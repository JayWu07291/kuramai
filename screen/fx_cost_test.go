package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func jpyAccounts(cashJPY, esunJPY int64, pools map[string]rules.FxPool) syncer.Accounts {
	orig := func(v int64) *int64 { return &v }
	return syncer.Accounts{
		LedgerVersion: 9,
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "esun", Name: "玉山", Currency: "TWD", SortOrder: 1},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true, SortOrder: 2},
			{ID: "esun-jpy", Name: "玉山（JPY）", Currency: "JPY", SortOrder: 3},
		},
		Balances: []syncer.AccountBalance{
			{PaymentAccountID: "esun", Amount: -22600},
			{PaymentAccountID: "cash-jpy", Amount: 14500, OrigAmount: orig(cashJPY)},
			{PaymentAccountID: "esun-jpy", Amount: 8100, OrigAmount: orig(esunJPY)},
		},
		FxPools: pools,
	}
}

func accountsOf(acc syncer.Accounts) *screen.App {
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	a.AccountsRead(acc, nil)
	return a
}

func TestAForeignAccountsTWDCostIsItsBalanceTimesTheCurrencysFxCost(t *testing.T) {
	a := accountsOf(jpyAccounts(5000000, 3000000, map[string]rules.FxPool{"JPY": {Balance: 8000000, Cost: 22600}}))
	for id, want := range map[string]screen.AccountRow{
		"cash-jpy": {ID: "cash-jpy", Name: "現金（JPY）", Balance: "TWD 14,125", Orig: "JPY 50,000", FxCost: "換匯成本 0.2825"},
		"esun-jpy": {ID: "esun-jpy", Name: "玉山（JPY）", Balance: "TWD 8,475", Orig: "JPY 30,000", FxCost: "換匯成本 0.2825"},
	} {
		if got := account(t, a, id); got != want {
			t.Errorf("帳戶 %+v，要 %+v", got, want)
		}
	}
}

func TestAForeignAccountSpentToZeroHasNoTWDCost(t *testing.T) {
	a := accountsOf(jpyAccounts(0, 3000000, map[string]rules.FxPool{"JPY": {Balance: 3000000, Cost: 8475}}))
	if got := account(t, a, "cash-jpy"); got.Balance != "TWD 0" || got.Orig != "JPY 0" || got.FxCost != "換匯成本 0.2825" {
		t.Errorf("現金（JPY）%+v", got)
	}
	if got := account(t, a, "esun-jpy").Balance; got != "TWD 8,475" {
		t.Errorf("玉山（JPY）的台幣成本 %s", got)
	}
}

func TestAForeignBalanceWithoutAnFxCostShowsItsPostingsSum(t *testing.T) {
	a := accountsOf(jpyAccounts(5000000, 0, map[string]rules.FxPool{"JPY": {}}))
	if got := account(t, a, "cash-jpy"); got.Balance != "TWD 14,500" || got.FxCost != "沒有換匯成本" {
		t.Errorf("現金（JPY）%+v", got)
	}
}

func TestAForeignAccountWithNeitherBalanceNorFxCostIsNotExchangedYet(t *testing.T) {
	a := accountsOf(jpyAccounts(0, 0, map[string]rules.FxPool{"JPY": {}}))
	if got := account(t, a, "esun-jpy"); got.Balance != "TWD 0" || got.FxCost != "還沒換匯" {
		t.Errorf("玉山（JPY）%+v", got)
	}
}

func TestAForeignAccountWhoseFxCostWasNeverCalculatedShowsADash(t *testing.T) {
	a := accountsOf(jpyAccounts(5000000, 3000000, nil))
	if got := account(t, a, "cash-jpy"); got.Balance != screen.Unknown || got.Orig != "JPY 50,000" {
		t.Errorf("現金（JPY）%+v", got)
	}
}

func TestOfflineTheAccountsScreenUsesTheLastCalculatedFxCost(t *testing.T) {
	worker := fakeworker.New(t)
	s := newSync(t, worker.URL)
	if _, err := s.ReadAccounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	worker.Close()
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	a.AccountsCached(s.CachedAccounts())
	if got := account(t, a, "cash-jpy"); got.Balance != "TWD 14,210" || got.FxCost != "換匯成本 0.29" {
		t.Errorf("現金（JPY）%+v", got)
	}
}

func TestAHomeCurrencyAccountKeepsItsBalanceBesideForeignAccounts(t *testing.T) {
	a := accountsOf(jpyAccounts(5000000, 3000000, map[string]rules.FxPool{"JPY": {Balance: 8000000, Cost: 22600}}))
	if got, want := account(t, a, "esun"), (screen.AccountRow{ID: "esun", Name: "玉山", Balance: "TWD -22,600"}); got != want {
		t.Errorf("玉山 %+v，要 %+v", got, want)
	}
}

func TestATWDCostOfHalfADollarRoundsAwayFromZero(t *testing.T) {
	for orig, want := range map[int64]string{100: "TWD 1", -100: "TWD -1"} {
		a := accountsOf(jpyAccounts(orig, 100, map[string]rules.FxPool{"JPY": {Balance: 200, Cost: 1}}))
		if got := account(t, a, "cash-jpy"); got.Balance != want || got.FxCost != "換匯成本 0.5" {
			t.Errorf("JPY %d：%+v，要 %s", orig, got, want)
		}
	}
}

func TestAnFxCostShowsAtMostFourDecimals(t *testing.T) {
	a := accountsOf(jpyAccounts(300, 0, map[string]rules.FxPool{"JPY": {Balance: 300, Cost: 1}}))
	if got := account(t, a, "cash-jpy").FxCost; got != "換匯成本 0.3333" {
		t.Errorf("文字 %q", got)
	}
}
