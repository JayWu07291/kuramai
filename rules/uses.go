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
	Merchants    Uses               `json:"merchants"`
	Tags         Uses               `json:"tags"`
	MerchantLast map[string]Prefill `json:"merchant_last"`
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
	return byUseThenName(merchants, u, func(m Merchant) (string, string) { return m.ID, m.Name })
}

func TagsByUse(tags []Tag, u Uses) []Tag {
	return byUseThenName(tags, u, func(t Tag) (string, string) { return t.ID, t.Name })
}

func byUseThenName[T any](xs []T, u Uses, idName func(T) (string, string)) []T {
	out := slices.Clone(xs)
	slices.SortStableFunc(out, func(a, b T) int {
		idA, nameA := idName(a)
		idB, nameB := idName(b)
		return cmp.Or(u.compare(idA, idB), cmp.Compare(nameA, nameB), cmp.Compare(idA, idB))
	})
	return out
}
