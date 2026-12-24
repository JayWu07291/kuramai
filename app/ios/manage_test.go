package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestTagsAndMerchantsShowHowOftenTheyWereUsed(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	a.state.ApplySettings(categorySettings(), rules.Uses{}, rules.MerchantTagUses{
		Merchants: rules.Uses{Counts: map[string]int{"bakery": 12}},
		Tags:      rules.Uses{Counts: map[string]int{"trip": 3}},
	})
	tt.Frame()
	click(t, tt, "標籤")
	tt.Frame()
	wantTexts(t, tt, "旅行", "用過 3 次")
	click(t, tt, "店家")
	tt.Frame()
	wantTexts(t, tt, "麵包店", "用過 12 次")
}

func TestATagCanOnlyBeRenamed(t *testing.T) {
	_, tt := categoriesShown(t, categorySettings())
	click(t, tt, "標籤")
	tap(t, tt, "標籤 旅行")
	tt.Frame()
	wantTexts(t, tt, "修改標籤")
	noButtons(t, tt, "刪除", "刪除這個標籤", "封存這個標籤")
}
