package syncer_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

type fakeRates struct {
	srv *httptest.Server

	mu      sync.Mutex
	answers map[string]http.HandlerFunc
	asked   []string
}

func newFakeRates(t *testing.T) *fakeRates {
	t.Helper()
	f := &fakeRates{answers: map[string]http.HandlerFunc{}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRates) urls() []string {
	return []string{f.srv.URL + "/first/{tag}/{code}.min.json", f.srv.URL + "/second/{tag}/{code}.min.json"}
}

func (f *fakeRates) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.asked = append(f.asked, r.URL.Path)
	answer, ok := f.answers[r.URL.Path]
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	answer(w, r)
}

func (f *fakeRates) on(source, tag, code string, answer http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[fmt.Sprintf("/%s/%s/%s.min.json", source, tag, code)] = answer
}

func (f *fakeRates) takeAsked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	asked := f.asked
	f.asked = nil
	return slices.Clone(asked)
}

func twd(code, rate string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"date":"2026-11-11","%s":{"twd":%s,"usd":0.0065}}`, code, rate)
	}
}

func hang(w http.ResponseWriter, r *http.Request) {
	<-r.Context().Done()
}
