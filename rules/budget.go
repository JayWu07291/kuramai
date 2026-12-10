package rules

import (
	"maps"
	"slices"
	"time"
)

type Budget struct {
	Total      int64
	ByCategory map[string]int64
}

type SaveBudget struct{ Budget Budget }

func (SaveBudget) change() {}

func ValidateBudget(b Budget, categories []Category) error {
	if b.Total < 0 {
		return inputError(CodeInvalidBudget, "每月總預算不得是負數")
	}
	var sum int64
	for _, id := range slices.Sorted(maps.Keys(b.ByCategory)) {
		amount := b.ByCategory[id]
		c, ok := find(categories, func(c Category) bool { return c.ID == id })
		if !ok || c.Kind != KindExpense {
			return inputError(CodeInvalidBudget, "只有支出主類別可以設預算")
		}
		if amount < 0 {
			return inputError(CodeInvalidBudget, c.Name+"的預算不得是負數")
		}
		sum += amount
	}
	if sum > b.Total {
		return inputError(CodeBudgetExceeded, "主類別的預算合計不得超過每月總預算")
	}
	return nil
}

func (s *settings) saveBudget(b Budget) error {
	if err := s.once("budget", ""); err != nil {
		return err
	}
	if err := ValidateBudget(b, s.set.Categories); err != nil {
		return err
	}
	b.ByCategory = maps.Clone(b.ByCategory)
	s.set.Budget = b
	s.commit.Rows.Budget = &b
	return nil
}

const (
	BudgetNearAlert = 80
	BudgetFullAlert = 100
)

type BudgetUsage struct {
	Limit          int64
	Spent          int64
	Remaining      int64
	DailyAvailable int64
	AlertLevel     int
}

func BudgetUsageOf(limit, spent int64, month, today string) BudgetUsage {
	u := BudgetUsage{Limit: limit, Spent: spent, Remaining: limit - spent}
	switch {
	case limit <= 0:
	case spent*100 >= limit*BudgetFullAlert:
		u.AlertLevel = BudgetFullAlert
	case spent*100 >= limit*BudgetNearAlert:
		u.AlertLevel = BudgetNearAlert
	}
	first, err := time.Parse("2006-01", month)
	day, err2 := time.Parse(time.DateOnly, today)
	if err != nil || err2 != nil || limit <= 0 {
		return u
	}
	end := first.AddDate(0, 1, 0)
	switch {
	case day.Before(first):
		u.DailyAvailable = limit / int64(daysBetween(first, end))
	case day.Before(end) && u.Remaining > 0:
		u.DailyAvailable = u.Remaining / int64(daysBetween(day, end))
	}
	return u
}

func daysBetween(from, to time.Time) int {
	return int(to.Sub(from).Hours() / 24)
}
