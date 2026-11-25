package screen_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func accountsApp(t *testing.T, worker string) *screen.App {
	t.Helper()
	s := newSync(t, worker)
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	acc, err := s.ReadAccounts(t.Context())
	a.AccountsRead(acc, err)
	return a
}

func TestForeignAccountShowsItsOriginalCurrencyBalance(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	if r := account(t, a, "cash-jpy"); r.Name != "現金（JPY）" || r.Balance != "TWD 14,210" || r.Orig != "JPY 49,000" {
		t.Errorf("外幣帳戶 %+v", r)
	}
}

func TestHomeCurrencyAccountShowsOnlyItsBalance(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	for id, want := range map[string]screen.AccountRow{
		"esun": {ID: "esun", Name: "玉山", Icon: "landmark", Balance: "TWD -14,500", Opening: "還沒設定期初餘額"},
		"cash": {ID: "cash", Name: "現金", Icon: "wallet", IsCash: true, Balance: "TWD 0", Opening: "期初 TWD 1,000・2026-11-01"},
	} {
		if got := account(t, a, id); got != want {
			t.Errorf("帳戶 %+v，要 %+v", got, want)
		}
	}
}

func TestAnAccountWithoutAReadBalanceShowsADash(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	a.AccountsRead(syncer.Accounts{PaymentAccounts: []rules.PaymentAccount{{ID: "new", Name: "新帳戶", Currency: "TWD"}}}, nil)
	if got := account(t, a, "new").Balance; got != screen.Unknown {
		t.Errorf("餘額 %q", got)
	}
}

func TestRejectedWorkerReadShowsLoginRequired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	if a := accountsApp(t, srv.URL); a.Phase != screen.PhaseRelogin {
		t.Errorf("階段 %v，要重新登入", a.Phase)
	}
}

func TestFirstLaunchShowsLoginWithoutLoginRequired(t *testing.T) {
	if a := screen.New(false, true, today, screen.Preferences{}); a.Phase != screen.PhaseLogin {
		t.Errorf("階段 %v，要登入", a.Phase)
	}
}

func TestAccountsReadThatEndsAfterLogoutKeepsTheLoginScreen(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsLoading()
	a.AuthStarted()
	a.LogoutFinished(nil)
	a.AccountsRead(syncer.Accounts{}, auth.ErrLoginRequired)
	if a.Phase != screen.PhaseLogin {
		t.Errorf("登出後階段 %v，要登入", a.Phase)
	}
}

func TestAnAccountShowsItsIconOrTheDefaultOfItsKind(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsRead(syncer.Accounts{PaymentAccounts: []rules.PaymentAccount{
		{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true},
		{ID: "esun", Name: "玉山", Currency: "TWD"},
		{ID: "trip", Name: "旅費", Currency: "TWD", Icon: "plane"},
	}}, nil)
	for id, want := range map[string]string{"cash": "wallet", "esun": "landmark", "trip": "plane"} {
		if got := account(t, a, id).Icon; got != want {
			t.Errorf("%s 的圖示 %q，要 %q", id, got, want)
		}
	}
}
