package rules

import (
	"cmp"
	"slices"
)

type SubcategoryUses struct {
	Counts        map[string]int    `json:"counts"`
	LastCreatedAt map[string]string `json:"last_created_at"`
}

func SubcategoriesByUse(kind Kind, categories []Category, subcategories []Subcategory, u SubcategoryUses) []Subcategory {
	place := map[string]int{}
	for i, c := range categories {
		place[c.ID] = i
	}
	out := SelectableSubcategories(kind, categories, subcategories)
	slices.SortStableFunc(out, func(a, b Subcategory) int {
		return cmp.Or(
			cmp.Compare(u.Counts[b.ID], u.Counts[a.ID]),
			cmp.Compare(u.LastCreatedAt[b.ID], u.LastCreatedAt[a.ID]),
			cmp.Compare(place[a.CategoryID], place[b.CategoryID]),
		)
	})
	return out
}

func MostUsedSubcategory(kind Kind, categories []Category, subcategories []Subcategory, u SubcategoryUses) (Subcategory, bool) {
	subs := SubcategoriesByUse(kind, categories, subcategories, u)
	if len(subs) == 0 {
		return Subcategory{}, false
	}
	return subs[0], true
}
