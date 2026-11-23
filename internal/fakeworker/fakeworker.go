package fakeworker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func New(t testing.TB) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	for path, name := range map[string]string{
		"/api/transactions":         "transactions-200.json",
		"/api/monthly-summary":      "monthly-summary-200.json",
		"/api/payment-accounts":     "payment-accounts-200.json",
		"/api/categories":           "categories-200.json",
		"/api/merchants":            "merchants-200.json",
		"/api/balances":             "balances-200.json",
		"/api/tags":                 "tags-200.json",
		"/api/account-transactions": "account-transactions-200.json",
		"/api/fx-transactions":      "fx-transactions-200.json",
		"/api/item-usage":           "item-usage-200.json",
		"/api/subcategory-uses":     "subcategory-uses-200.json",
	} {
		var body map[string]json.RawMessage
		ReadExample(t, name, &body)
		body["ledgerVersion"] = json.RawMessage("9")
		if path == "/api/payment-accounts" {
			body["payment_accounts"] = withFxAccount(t, body["payment_accounts"])
		}
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func withFxAccount(t testing.TB, accounts json.RawMessage) json.RawMessage {
	t.Helper()
	var all []json.RawMessage
	if err := json.Unmarshal(accounts, &all); err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Rows struct {
			PaymentAccounts []json.RawMessage `json:"payment_accounts"`
		} `json:"rows"`
	}
	ReadExample(t, "commit-request-fx.json", &fx)
	out, err := json.Marshal(append(all, fx.Rows.PaymentAccounts...))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func ReadExample(t testing.TB, name string, v any) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "api-examples", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}
