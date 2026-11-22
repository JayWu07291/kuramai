package syncer_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/syncer"
)

var examples = map[string]string{
	"/api/transactions":          "transactions-200.json",
	"/api/monthly-summary":       "monthly-summary-200.json",
	"/api/payment-accounts":      "payment-accounts-200.json",
	"/api/categories":            "categories-200.json",
	"/api/merchants":             "merchants-200.json",
	"/api/balances":              "balances-200.json",
	"/api/fx-transactions":       "fx-transactions-200.json",
	"/api/account-transactions":  "account-transactions-200.json",
	"/api/transactions-by-id":    "transactions-by-id-200.json",
	"/api/estimate-transactions": "estimate-transactions-200.json",
}

type fakeAPI struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	version int
	paths   []string
	before  func(path string)
	broken  string
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, version: 8}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := examples[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	before, broken := f.before, f.broken
	f.mu.Unlock()
	if r.URL.Path == broken {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if before != nil {
		before(r.URL.Path)
	}
	var body map[string]json.RawMessage
	data, err := os.ReadFile("../api-examples/" + name)
	if err == nil {
		err = json.Unmarshal(data, &body)
	}
	if err != nil {
		f.t.Errorf("讀不到範例 %s：%v", name, err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	f.mu.Lock()
	body["ledgerVersion"], _ = json.Marshal(f.version)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func (f *fakeAPI) setVersion(v int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version = v
}

func (f *fakeAPI) onRequest(fn func(path string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = fn
}

func (f *fakeAPI) breakEndpoint(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.broken = path
}

func (f *fakeAPI) takePaths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	paths := f.paths
	f.paths = nil
	slices.Sort(paths)
	return paths
}

func newSync(t *testing.T, f *fakeAPI, dir string) *syncer.Sync {
	t.Helper()
	return syncer.New(syncer.Config{
		BaseURL:  f.srv.URL,
		HTTP:     http.DefaultClient,
		CacheDir: dir,
		Now:      func() time.Time { return time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC) },
	})
}
