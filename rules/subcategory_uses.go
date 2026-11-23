package rules

import (
	"cmp"
	"slices"
)

type SubcategoryUses struct {
	Counts map[string]int `json:"counts"`
}

func SubcategoriesByUse(kind Kind, categories []Category, subcategories []Subcategory, u SubcategoryUses) []Subcategory {
	place := map[string]int{}
	for i, c := range categories {
		place[c.ID] = i
	}
	out := SelectableSubcategories(kind, categories, subcategories)
	slices.SortStableFunc(out, func(a, b Subcategory) int {
		return cmp.Or(
			cmp.Compare(place[a.CategoryID], place[b.CategoryID]),
			cmp.Compare(u.Counts[b.ID], u.Counts[a.ID]),
		)
	})
	return out
}

func MostUsedSubcategory(kind Kind, categories []Category, subcategories []Subcategory, u SubcategoryUses) (Subcategory, bool) {
	subs := SubcategoriesByUse(kind, categories, subcategories, u)
	if len(subs) == 0 {
		return Subcategory{}, false
	}
	best := subs[0]
	for _, s := range subs[1:] {
		if u.Counts[s.ID] > u.Counts[best.ID] {
			best = s
		}
	}
	return best, true
}
