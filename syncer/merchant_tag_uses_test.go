package syncer_test

import (
	"maps"
	"testing"
	"time"
)

var exampleMerchantCounts = map[string]int{"family": 1, "seven": 2}

var exampleTagCounts = map[string]int{"trip": 2, "work": 1}

func TestMerchantTagUsesAreRead(t *testing.T) {
	f := newFakeAPI(t)
	s := syncOn(t, f, t.TempDir(), time.Date(2026, 11, 11, 16, 30, 0, 0, time.UTC))
	u, err := s.ReadMerchantTagUses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(u.Merchants.Counts, exampleMerchantCounts) || !maps.Equal(u.Tags.Counts, exampleTagCounts) {
		t.Errorf("使用次數 = %v %v，要 %v %v", u.Merchants.Counts, u.Tags.Counts, exampleMerchantCounts, exampleTagCounts)
	}
}

func TestCachedMerchantTagUsesAreReadOfflineTheNextDay(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	day := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	if _, ok := syncOn(t, f, dir, day).CachedMerchantTagUses(); ok {
		t.Fatal("沒讀過就有快取的使用次數")
	}
	if _, err := syncOn(t, f, dir, day).ReadMerchantTagUses(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()

	nextDay := syncOn(t, f, dir, day.AddDate(0, 0, 1))
	if _, err := nextDay.ReadMerchantTagUses(t.Context()); err == nil {
		t.Fatal("離線時讀取應該失敗")
	}
	u, ok := nextDay.CachedMerchantTagUses()
	if !ok || !maps.Equal(u.Merchants.Counts, exampleMerchantCounts) || !maps.Equal(u.Tags.Counts, exampleTagCounts) {
		t.Errorf("隔天離線時的快取 = %v %v %v", u.Merchants.Counts, u.Tags.Counts, ok)
	}
}
