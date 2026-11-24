package syncer_test

import (
	"maps"
	"net/url"
	"testing"
	"time"
)

var exampleCounts = map[string]int{"breakfast": 1, "lunch": 3, "salary": 1}

func TestSubcategoryUsesAreReadFromTheFirstOf90DaysInTaiwan(t *testing.T) {
	f := newFakeAPI(t)
	s := syncOn(t, f, t.TempDir(), time.Date(2026, 11, 11, 16, 30, 0, 0, time.UTC))
	u, err := s.ReadSubcategoryUses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(f.lastQuery("/api/subcategory-uses"))
	if q.Get("since") != "2026-08-15" {
		t.Errorf("查詢 = %v，要 since=2026-08-15", q)
	}
	if !maps.Equal(u.Counts, exampleCounts) {
		t.Errorf("使用次數 = %v，要 %v", u.Counts, exampleCounts)
	}
}

func TestCachedSubcategoryUsesAreReadOfflineAfterTheSinceDateMoves(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	day := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	if _, ok := syncOn(t, f, dir, day).CachedSubcategoryUses(); ok {
		t.Fatal("沒讀過就有快取的使用次數")
	}
	if _, err := syncOn(t, f, dir, day).ReadSubcategoryUses(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()

	nextDay := syncOn(t, f, dir, day.AddDate(0, 0, 1))
	if _, err := nextDay.ReadSubcategoryUses(t.Context()); err == nil {
		t.Fatal("離線時讀取應該失敗")
	}
	u, ok := nextDay.CachedSubcategoryUses()
	if !ok || !maps.Equal(u.Counts, exampleCounts) {
		t.Errorf("隔天離線時的快取 = %v %v，要 %v", u.Counts, ok, exampleCounts)
	}
}

func TestASentTransactionDoesNotChangeTheCachedUses(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	if _, err := s.ReadSubcategoryUses(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), submission(t, cashExpense("2026-11-12", 90_000))); err != nil {
		t.Fatal(err)
	}
	u, ok := s.CachedSubcategoryUses()
	if !ok || !maps.Equal(u.Counts, exampleCounts) {
		t.Errorf("送出後的快取 = %v %v，要 %v", u.Counts, ok, exampleCounts)
	}
}
