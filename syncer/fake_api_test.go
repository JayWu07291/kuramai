package syncer_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

var examples = map[string]string{
	"/api/transactions":          "transactions-200.json",
	"/api/monthly-summary":       "monthly-summary-200.json",
	"/api/payment-accounts":      "payment-accounts-200.json",
	"/api/categories":            "categories-200.json",
	"/api/merchants":             "merchants-200.json",
	"/api/tags":                  "tags-200.json",
	"/api/balances":              "balances-200.json",
	"/api/fx-transactions":       "fx-transactions-200.json",
	"/api/account-transactions":  "account-transactions-200.json",
	"/api/transactions-by-id":    "transactions-by-id-200.json",
	"/api/estimate-transactions": "estimate-transactions-200.json",
	"/api/item-usage":            "item-usage-200.json",
	"/api/subcategory-uses":      "subcategory-uses-200.json",
	"/api/merchant-tag-uses":     "merchant-tag-uses-200.json",
}

type fakeAPI struct {
	t     *testing.T
	srv   *httptest.Server
	rates *fakeRates

	mu      sync.Mutex
	version int
	paths   []string
	queries map[string]string
	before  func(path string)
	broken  string
	fx      bool
	byID    string
	commits []commitRequest
	answers []http.HandlerFunc
}

type commitRequest struct {
	CommitID      string         `json:"commitId"`
	LedgerVersion int            `json:"ledgerVersion"`
	Targets       []rules.Target `json:"targets"`
	Rows          rules.Rows     `json:"rows"`
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, version: 8, rates: newFakeRates(t)}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if got := r.Header.Get(syncer.APIVersionHeader); got != strconv.Itoa(syncer.APIVersion) {
		f.t.Errorf("%s %s 帶的 API 版本是 %q，要 %d", r.Method, r.URL.Path, got, syncer.APIVersion)
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/commit" {
		f.commit(w, r)
		return
	}
	name, ok := examples[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	if f.queries == nil {
		f.queries = map[string]string{}
	}
	f.queries[r.URL.Path] = r.URL.RawQuery
	before, broken := f.before, f.broken
	f.mu.Unlock()
	if r.URL.Path == broken {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if before != nil {
		before(r.URL.Path)
	}
	if r.URL.Path == "/api/transactions-by-id" && f.byIDFile() != "" {
		name = f.byIDFile()
	}
	f.serve(w, http.StatusOK, name)
}

func (f *fakeAPI) serveByIDFrom(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID = name
}

func (f *fakeAPI) byIDFile() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byID
}

func (f *fakeAPI) serve(w http.ResponseWriter, code int, name string) {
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
	fx := f.fx
	f.mu.Unlock()
	if fx && name == "payment-accounts-200.json" {
		body["payment_accounts"] = f.withFxAccount(body["payment_accounts"])
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func (f *fakeAPI) commit(w http.ResponseWriter, r *http.Request) {
	var body commitRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		f.t.Errorf("送出的內容不是 JSON：%v", err)
	}
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.commits = append(f.commits, body)
	answer := f.accept
	if len(f.answers) > 0 {
		answer, f.answers = f.answers[0], f.answers[1:]
	}
	f.mu.Unlock()
	answer(w, r)
}

func (f *fakeAPI) accept(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	f.version++
	f.mu.Unlock()
	f.serve(w, http.StatusOK, "commit-200.json")
}

func (f *fakeAPI) stale(version int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		f.setVersion(version)
		f.serve(w, http.StatusConflict, "commit-409.json")
	}
}

func updateRequired(w http.ResponseWriter, _ *http.Request) {
	data, err := os.ReadFile("../api-examples/update-required-426.json")
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUpgradeRequired)
	_, _ = w.Write(data)
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func (f *fakeAPI) answer(answers ...http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = answers
}

func (f *fakeAPI) takeCommits() []commitRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	commits := f.commits
	f.commits = nil
	return commits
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

func (f *fakeAPI) lastQuery(path string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries[path]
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
		Sleep:    func(context.Context, time.Duration) error { return nil },
		Actor:    "iphone",
		RateURLs: f.rates.urls(),
	})
}

func (f *fakeAPI) addFxAccount() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fx = true
}

func (f *fakeAPI) withFxAccount(accounts json.RawMessage) json.RawMessage {
	var all []json.RawMessage
	var fx struct {
		Rows struct {
			PaymentAccounts []json.RawMessage `json:"payment_accounts"`
		} `json:"rows"`
	}
	data, err := os.ReadFile("../api-examples/commit-request-fx.json")
	if err == nil {
		err = json.Unmarshal(data, &fx)
	}
	if err == nil {
		err = json.Unmarshal(accounts, &all)
	}
	if err != nil {
		f.t.Errorf("加不進外幣帳戶：%v", err)
	}
	out, _ := json.Marshal(append(all, fx.Rows.PaymentAccounts...))
	return out
}
