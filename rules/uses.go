package rules

import (
	"cmp"
	"slices"
)

type Uses struct {
	Counts        map[string]int    `json:"counts"`
	LastCreatedAt map[string]string `json:"last_created_at"`
}

type MerchantTagUses struct {
	Merchants Uses `json:"merchants"`
	Tags      Uses `json:"tags"`
}

func compareUses(countA, countB int, lastA, lastB string) int {
	return cmp.Or(cmp.Compare(countB, countA), cmp.Compare(lastB, lastA))
}

func (u Uses) compare(a, b string) int {
	return compareUses(u.Counts[a], u.Counts[b], u.LastCreatedAt[a], u.LastCreatedAt[b])
}

func SubcategoriesByUse(kind Kind, categories []Category, subcategories []Subcategory, u Uses) []Subcategory {
	place := map[string]int{}
	for i, c := range categories {
		place[c.ID] = i
	}
	out := SelectableSubcategories(kind, categories, subcategories)
	slices.SortStableFunc(out, func(a, b Subcategory) int {
		return cmp.Or(u.compare(a.ID, b.ID), cmp.Compare(place[a.CategoryID], place[b.CategoryID]))
	})
	return out
}

func MostUsedSubcategory(kind Kind, categories []Category, subcategories []Subcategory, u Uses) (Subcategory, bool) {
	subs := SubcategoriesByUse(kind, categories, subcategories, u)
	if len(subs) == 0 {
		return Subcategory{}, false
	}
	return subs[0], true
}

func MerchantsByUse(merchants []Merchant, u Uses) []Merchant {
	out := slices.Clone(merchants)
	slices.SortStableFunc(out, func(a, b Merchant) int {
		return cmp.Or(u.compare(a.ID, b.ID), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func TagsByUse(tags []Tag, u Uses) []Tag {
	out := slices.Clone(tags)
	slices.SortStableFunc(out, func(a, b Tag) int {
		return cmp.Or(u.compare(a.ID, b.ID), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}
