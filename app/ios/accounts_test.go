package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func fakeWorker(t *testing.T) *httptest.Server {
	t.Helper()
	var accounts struct {
		LedgerVersion   int               `json:"ledgerVersion"`
		PaymentAccounts []json.RawMessage `json:"payment_accounts"`
	}
	readExample(t, "payment-accounts-200.json", &accounts)
	var fx struct {
		Rows struct {
			PaymentAccounts []json.RawMessage `json:"payment_accounts"`
		} `json:"rows"`
	}
	readExample(t, "commit-request-fx.json", &fx)
	accounts.PaymentAccounts = append(accounts.PaymentAccounts, fx.Rows.PaymentAccounts...)
	balances, err := os.ReadFile("../../api-examples/balances-200.json")
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/payment-accounts", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(accounts)
	})
	mux.HandleFunc("GET /api/balances", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(balances)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func readExample(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile("../../api-examples/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func readyApp(t *testing.T, worker string) *app {
	t.Helper()
	a := &app{state: screen.New(true)}
	acc, err := screen.ReadAccounts(t.Context(), screen.NewWorker(worker, http.DefaultClient))
	a.state.AccountsRead(acc, err)
	return a
}

func TestForeignAccountShowsItsOriginalCurrencyBalance(t *testing.T) {
	a := readyApp(t, fakeWorker(t).URL)
	tt := ui.NewTester(a.view, 402, 874)
	for _, want := range []string{"現金（JPY）", "TWD 14,210", "JPY 49,000"} {
		if !tt.HasText(want) {
			t.Errorf("沒有 %q：texts %q", want, tt.Texts())
		}
	}
}

func TestHomeCurrencyAccountShowsOnlyItsBalance(t *testing.T) {
	a := readyApp(t, fakeWorker(t).URL)
	tt := ui.NewTester(a.view, 402, 874)
	for _, want := range []string{"玉山", "TWD -14,500", "台新", "TWD 0"} {
		if !tt.HasText(want) {
			t.Errorf("沒有 %q：texts %q", want, tt.Texts())
		}
	}
}

func TestRejectedWorkerReadShowsLoginRequired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	a := readyApp(t, srv.URL)

	tt := ui.NewTester(a.view, 402, 874)
	if !tt.HasText("需要重新登入") {
		t.Errorf("texts %q", tt.Texts())
	}
	if _, ok := tt.Find("用瀏覽器登入"); !ok {
		t.Error("沒有登入的按鈕")
	}
}

func TestFirstLaunchShowsLoginWithoutLoginRequired(t *testing.T) {
	a := &app{state: screen.New(false)}
	tt := ui.NewTester(a.view, 402, 874)
	if _, ok := tt.Find("用瀏覽器登入"); !ok {
		t.Errorf("沒有登入的按鈕：texts %q", tt.Texts())
	}
	if tt.HasText("需要重新登入") {
		t.Error("第一次打開就顯示「需要重新登入」")
	}
}

func TestSettingsTabShowsVersionAndLogout(t *testing.T) {
	a := readyApp(t, fakeWorker(t).URL)
	a.about = about{version: "0.1.0", build: "12"}
	tt := ui.NewTester(a.view, 402, 874)
	if err := tt.Click("設定"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("版本 0.1.0（build 12）") {
		t.Errorf("texts %q", tt.Texts())
	}
	if _, ok := tt.Find("登出"); !ok {
		t.Error("沒有「登出」")
	}
}

func TestAccountsReadThatEndsAfterLogoutKeepsTheLoginScreen(t *testing.T) {
	a := &app{state: screen.New(true)}
	a.state.AccountsLoading()
	a.state.AuthStarted()
	a.state.LogoutFinished(nil)
	a.state.AccountsRead(screen.Accounts{}, auth.ErrLoginRequired)

	tt := ui.NewTester(a.view, 402, 874)
	if tt.HasText("需要重新登入") {
		t.Error("登出後顯示「需要重新登入」")
	}
}
