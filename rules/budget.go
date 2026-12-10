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

type BudgetLevel string

const (
	BudgetUnset   BudgetLevel = "unset"
	BudgetNormal  BudgetLevel = "normal"
	BudgetNear    BudgetLevel = "near"
	BudgetReached BudgetLevel = "reached"
)

type BudgetUsage struct {
	Budget         int64
	Spent          int64
	Remaining      int64
	DailyAvailable int64
	Level          BudgetLevel
}

func UseBudget(budget, spent int64, month, today string) BudgetUsage {
	u := BudgetUsage{Budget: budget, Spent: spent, Remaining: budget - spent}
	switch {
	case budget <= 0:
		u.Level = BudgetUnset
	case spent >= budget:
		u.Level = BudgetReached
	case spent*10 >= budget*8:
		u.Level = BudgetNear
	default:
		u.Level = BudgetNormal
	}
	if days := daysLeft(month, today); days > 0 && u.Remaining > 0 {
		u.DailyAvailable = u.Remaining / int64(days)
	}
	return u
}

func daysLeft(month, today string) int {
	first, err := time.Parse("2006-01", month)
	if err != nil {
		return 0
	}
	end := first.AddDate(0, 1, 0)
	day, err := time.Parse(time.DateOnly, today)
	if err != nil || !day.Before(end) {
		return 0
	}
	if day.Before(first) {
		day = first
	}
	return int(end.Sub(day).Hours() / 24)
}
