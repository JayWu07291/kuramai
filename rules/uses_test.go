package rules_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

type orderCase struct {
	name  string
	count int
	last  string
}

var orderCases = []orderCase{
	{"較舊的 2 次", 2, "2026-11-01T04:00:00Z"},
	{"沒用過", 0, ""},
	{"3 次", 3, "2026-10-01T04:00:00Z"},
	{"較新的 2 次", 2, "2026-11-05T04:00:00Z"},
}

var wantOrder = []string{"3 次", "較新的 2 次", "較舊的 2 次", "沒用過"}

func usesOfCases(cases []orderCase) rules.Uses {
	u := rules.Uses{Counts: map[string]int{}, LastCreatedAt: map[string]string{}}
	for _, c := range cases {
		if c.count > 0 {
			u.Counts[c.name], u.LastCreatedAt[c.name] = c.count, c.last
		}
	}
	return u
}

func TestItemsMerchantsAndTagsShareOneOrderByUses(t *testing.T) {
	orders := map[string]func() []string{
		"品項": func() []string {
			var u rules.ItemUsage
			for _, c := range orderCases {
				i := rules.ItemUse{Item: c.name, Count: c.count}
				if c.last != "" {
					i.LastCreatedAt = ptr(c.last)
				}
				u.Items = append(u.Items, i)
			}
			var out []string
			for _, c := range rules.ItemChoicesOf(u, lunchSub, usageAccounts).Items {
				out = append(out, c.Item)
			}
			return out
		},
		"店家": func() []string {
			var merchants []rules.Merchant
			for _, c := range orderCases {
				merchants = append(merchants, rules.Merchant{ID: c.name, Name: c.name})
			}
			var out []string
			for _, m := range rules.MerchantsByUse(merchants, usesOfCases(orderCases)) {
				out = append(out, m.ID)
			}
			return out
		},
		"標籤": func() []string {
			var tags []rules.Tag
			for _, c := range orderCases {
				tags = append(tags, rules.Tag{ID: c.name, Name: c.name})
			}
			var out []string
			for _, tag := range rules.TagsByUse(tags, usesOfCases(orderCases)) {
				out = append(out, tag.ID)
			}
			return out
		},
	}
	for name, order := range orders {
		t.Run(name, func(t *testing.T) {
			if got := order(); !slices.Equal(got, wantOrder) {
				t.Errorf("順序 = %v，要 %v", got, wantOrder)
			}
		})
	}
}

func TestUnusedMerchantsAndTagsFollowTheirNames(t *testing.T) {
	merchants := []rules.Merchant{{ID: "b", Name: "全家"}, {ID: "a", Name: "7-11"}}
	if got := rules.MerchantsByUse(merchants, rules.Uses{}); got[0].ID != "a" {
		t.Errorf("店家 = %v，要 7-11 在前", got)
	}
	tags := []rules.Tag{{ID: "b", Name: "旅行"}, {ID: "a", Name: "公司"}}
	if got := rules.TagsByUse(tags, rules.Uses{}); got[0].ID != "a" {
		t.Errorf("標籤 = %v，要 公司 在前", got)
	}
}

func TestMerchantTagUsesMatchesTheReadExample(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "api-examples", "merchant-tag-uses-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var body struct {
		LedgerVersion int `json:"ledgerVersion"`
		rules.MerchantTagUses
	}
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("範例無法解析：%v", err)
	}
	want := readExample(t, "merchant-tag-uses-200.json")
	delete(want, "ledgerVersion")
	assertShape(t, asJSON(t, body.MerchantTagUses), want)
}
