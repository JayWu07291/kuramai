package rates_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
)

type fakeRates struct {
	srv      *httptest.Server
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	asked    []string
}

func newFakeRates(t *testing.T) *fakeRates {
	t.Helper()
	f := &fakeRates{handlers: map[string]http.HandlerFunc{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked = append(f.asked, r.URL.Path)
		h := f.handlers[r.URL.Path]
		f.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRates) on(source, tag, code string, h http.HandlerFunc) {
	f.mu.Lock()
	f.handlers[fmt.Sprintf("/%s/%s/%s.min.json", source, tag, code)] = h
	f.mu.Unlock()
}

func (f *fakeRates) urls() []string {
	return []string{
		f.srv.URL + "/first/{tag}/{code}.min.json",
		f.srv.URL + "/second/{tag}/{code}.min.json",
	}
}

func (f *fakeRates) takeAsked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.asked)
	f.asked = nil
	return out
}

func twd(code, rate string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"date":"2026-11-11","%s":{"twd":%s}}`, code, rate)
	}
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func hang(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

func newClient(f *fakeRates, timeout time.Duration) *rates.Client {
	return rates.New(rates.Config{
		URLs:    f.urls(),
		Timeout: timeout,
		Now:     func() time.Time { return time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC) },
	})
}

func TestAPastDateUsesThatDaysSnapshot(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	f.on("first", "latest", "jpy", twd("jpy", "0.3"))
	if got, err := newClient(f, 0).MarketRate(t.Context(), "JPY", "2026-11-11"); err != nil || got != 0.2134 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}

func TestTodayAndFutureDatesUseLatest(t *testing.T) {
	t.Parallel()
	for _, date := range []string{"2026-11-12", "2026-11-20"} {
		t.Run(date, func(t *testing.T) {
			f := newFakeRates(t)
			f.on("first", date, "jpy", twd("jpy", "0.3"))
			f.on("first", "latest", "jpy", twd("jpy", "0.2134"))
			if got, err := newClient(f, 0).MarketRate(t.Context(), "JPY", date); err != nil || got != 0.2134 {
				t.Errorf("匯率 %v，錯誤 %v", got, err)
			}
		})
	}
}

func TestASnapshotMissingFromBothURLsReturnsAnErrorWithoutAskingLatest(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "latest", "jpy", twd("jpy", "0.2134"))
	f.on("second", "latest", "jpy", twd("jpy", "0.2134"))
	if got, err := newClient(f, 0).MarketRate(t.Context(), "JPY", "2024-01-05"); err == nil {
		t.Errorf("兩個來源都回 404 時不該取得匯率 %v", got)
	}
	want := []string{"/first/2024-01-05/jpy.min.json", "/second/2024-01-05/jpy.min.json"}
	if asked := f.takeAsked(); !slices.Equal(asked, want) {
		t.Errorf("請求路徑 %q，預期 %q", asked, want)
	}
}

func TestTheSecondURLIsTriedWhenTheFirstFails(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "2026-11-11", "jpy", status(http.StatusInternalServerError))
	f.on("second", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	if got, err := newClient(f, 0).MarketRate(t.Context(), "JPY", "2026-11-11"); err != nil || got != 0.2134 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}

func TestASnapshotFailingWithAnythingButNotFoundIsAnError(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "2026-11-11", "jpy", status(http.StatusInternalServerError))
	f.on("first", "latest", "jpy", twd("jpy", "0.2134"))
	if got, err := newClient(f, 0).MarketRate(t.Context(), "JPY", "2026-11-11"); err == nil {
		t.Errorf("用了 latest 的匯率 %v", got)
	}
	if asked := f.takeAsked(); slices.Contains(asked, "/first/latest/jpy.min.json") {
		t.Errorf("問了 latest：%q", asked)
	}
}

func withoutTWD(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(`{"date":"2026-11-11","jpy":{"usd":0.0065}}`))
}

func TestAResponseWithoutTWDIsAnError(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "2026-11-11", "jpy", withoutTWD)
	f.on("second", "2026-11-11", "jpy", withoutTWD)
	f.on("first", "latest", "jpy", twd("jpy", "0.2134"))
	if got, err := newClient(f, 0).MarketRate(t.Context(), "JPY", "2026-11-11"); err == nil {
		t.Errorf("沒有 twd 時給了匯率 %v", got)
	}
}

func TestASilentFirstURLTimesOutAndTheSecondIsTried(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "2026-11-11", "jpy", hang)
	f.on("second", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	got, err := newClient(f, 50*time.Millisecond).MarketRate(t.Context(), "JPY", "2026-11-11")
	if err != nil || got != 0.2134 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}

func TestTheFetchedRateIsKeptWithoutRoundingAndCachedInMemory(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "2026-11-11", "jpy", twd("jpy", "0.2156789012345"))
	c := newClient(f, 0)
	if _, ok := c.Cached("JPY", "2026-11-11"); ok {
		t.Fatal("抓取前不該有快取")
	}
	if got, err := c.MarketRate(t.Context(), "JPY", "2026-11-11"); err != nil || got != 0.2156789012345 {
		t.Fatalf("匯率 %v，錯誤 %v", got, err)
	}
	if got, ok := c.Cached("JPY", "2026-11-11"); !ok || got != 0.2156789012345 {
		t.Fatalf("Cached 回傳 (%v, %v)，要 (0.2156789012345, true)", got, ok)
	}
	if got, err := c.MarketRate(t.Context(), "JPY", "2026-11-11"); err != nil || got != 0.2156789012345 {
		t.Fatalf("快取匯率 %v，錯誤 %v", got, err)
	}
	if asked := f.takeAsked(); len(asked) != 1 {
		t.Errorf("重新抓取了 %d 次，預期只抓 1 次", len(asked))
	}
}

func TestFetchBatchCollectsFoundAndUnavailableRates(t *testing.T) {
	t.Parallel()
	f := newFakeRates(t)
	f.on("first", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	f.on("first", "2026-11-11", "usd", status(http.StatusBadGateway))
	var out rules.Rates
	days := []rules.RateDay{{Currency: "JPY", Date: "2026-11-11"}, {Currency: "USD", Date: "2026-11-11"}}
	if err := newClient(f, 0).FetchBatch(t.Context(), days, &out); err != nil {
		t.Fatal(err)
	}
	if out.Market["JPY"]["2026-11-11"] != 0.2134 {
		t.Errorf("JPY 匯率 = %v", out.Market["JPY"]["2026-11-11"])
	}
	if !slices.Equal(out.Unavailable, []rules.RateDay{{Currency: "USD", Date: "2026-11-11"}}) {
		t.Errorf("Unavailable = %v", out.Unavailable)
	}
}
