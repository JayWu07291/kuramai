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
	var accountTransactions http.Handler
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
		"/api/merchant-tag-uses":    "merchant-tag-uses-200.json",
	} {
		var body map[string]json.RawMessage
		ReadExample(t, name, &body)
		body["ledgerVersion"] = json.RawMessage("9")
		if path == "/api/payment-accounts" {
			body["payment_accounts"] = withFxAccount(t, body["payment_accounts"])
		}
		serve := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		})
		if path == "/api/account-transactions" {
			accountTransactions = serve
			continue
		}
		mux.Handle("GET "+path, serve)
	}
	byID := exampleTransactions(t, "transactions-by-id-200.json", "account-transactions-200.json", "fx-transactions-200.json")
	mux.HandleFunc("GET /api/transactions-by-id", func(w http.ResponseWriter, r *http.Request) {
		var found []json.RawMessage
		for _, id := range r.URL.Query()["id"] {
			if tx, ok := byID[id]; ok {
				found = append(found, tx)
			}
		}
		writeTransactions(w, found)
	})
	fx := exampleTransactions(t, "fx-transactions-200.json")
	mux.HandleFunc("GET /api/account-transactions", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("account") != "cash-jpy" {
			accountTransactions.ServeHTTP(w, r)
			return
		}
		var all []json.RawMessage
		for _, tx := range fx {
			all = append(all, tx)
		}
		writeTransactions(w, all)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func exampleTransactions(t testing.TB, names ...string) map[string]json.RawMessage {
	t.Helper()
	out := map[string]json.RawMessage{}
	for _, name := range names {
		var body struct {
			Transactions []json.RawMessage `json:"transactions"`
		}
		ReadExample(t, name, &body)
		for _, tx := range body.Transactions {
			var head struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(tx, &head); err != nil {
				t.Fatal(err)
			}
			out[head.ID] = tx
		}
	}
	return out
}

func writeTransactions(w http.ResponseWriter, txs []json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ledgerVersion": 9, "transactions": txs})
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
