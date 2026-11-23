package syncer_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

func syncOn(t *testing.T, f *fakeAPI, dir string, now time.Time) *syncer.Sync {
	t.Helper()
	return syncer.New(syncer.Config{
		BaseURL:  f.srv.URL,
		HTTP:     http.DefaultClient,
		CacheDir: dir,
		Now:      func() time.Time { return now },
		Sleep:    func(context.Context, time.Duration) error { return nil },
		Actor:    "iphone",
		RateURLs: f.rates.urls(),
	})
}

func itemNamesOf(u rules.ItemUsage) []string {
	var out []string
	for _, i := range u.Items {
		out = append(out, i.Item)
	}
	return out
}

func TestItemUsageIsReadFromTheFirstOf90DaysInTaiwan(t *testing.T) {
	f := newFakeAPI(t)
	s := syncOn(t, f, t.TempDir(), time.Date(2026, 11, 11, 16, 30, 0, 0, time.UTC))
	u, err := s.ReadItemUsage(t.Context(), "lunch")
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(f.lastQuery("/api/item-usage"))
	if q.Get("subcategory") != "lunch" || q.Get("since") != "2026-08-15" {
		t.Errorf("查詢 = %v，要 lunch 和 2026-08-15", q)
	}
	if len(u.Items) != 3 || u.LastPayment.Expense == nil || u.LastPayment.Expense.PaymentAccountID != "esun" {
		t.Errorf("品項使用紀錄 = %+v", u)
	}
}

func TestCachedItemUsageIsReadOfflineAfterTheSinceDateMoves(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	day := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	if _, err := syncOn(t, f, dir, day).ReadItemUsage(t.Context(), "lunch"); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()

	nextDay := syncOn(t, f, dir, day.AddDate(0, 0, 1))
	if _, err := nextDay.ReadItemUsage(t.Context(), "lunch"); err == nil {
		t.Fatal("離線時讀取應該失敗")
	}
	u, ok := nextDay.CachedItemUsage("lunch")
	if !ok {
		t.Fatal("隔天離線時讀不到快取的品項使用紀錄")
	}
	if got := itemNamesOf(u); len(got) != 3 || got[2] != "牛肉麵" {
		t.Errorf("品項 = %v", got)
	}
	if _, ok := nextDay.CachedItemUsage("dinner"); ok {
		t.Error("沒讀過的子類別在快取中")
	}
}
