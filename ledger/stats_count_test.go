package ledger

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
)

func TestStatsCountTransactionsPerCategoryAndSubcategory(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	nov, err := s.Stats(bg, view.StatsQuery{Tab: "expense", Period: view.PeriodMonth, Anchor: "2026-11"})
	if err != nil {
		t.Fatal(err)
	}
	food := nov.Categories[0]
	if food.Count != 3 || food.Subcategories[0].Count != 2 || food.Subcategories[1].Count != 1 || nov.Categories[1].Count != 1 {
		t.Errorf("11 月筆數：飲食 %d（午餐 %d、飲料 %d）、交通 %d，要 3（2、1）與 1", food.Count, food.Subcategories[0].Count, food.Subcategories[1].Count, nov.Categories[1].Count)
	}
}

func TestFirstTransactionDateSkipsOpeningBalancesAndDeletedRows(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	if got, err := s.FirstTransactionDate(bg); err != nil || got != "" {
		t.Fatalf("空帳本的第 1 筆交易日 %q（%v），要空字串", got, err)
	}
	s = statsStore(t)
	if got, err := s.FirstTransactionDate(bg); err != nil || got != "2026-11-02" {
		t.Errorf("第 1 筆交易日 %q（%v），要 2026-11-02", got, err)
	}
}
