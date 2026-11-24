package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestEveryIconCodeHasOneSVG(t *testing.T) {
	for _, code := range rules.Icons {
		if _, ok := categoryIcons[code]; !ok {
			t.Errorf("代碼 %q 沒有 SVG", code)
		}
	}
	if len(categoryIcons) != len(rules.Icons) {
		t.Errorf("有 %d 個 SVG，代碼有 %d 個", len(categoryIcons), len(rules.Icons))
	}
}

func TestASubcategoryWithoutAnIconShowsEllipsis(t *testing.T) {
	if categoryIcon("") != categoryIcons["ellipsis"] || categoryIcon("沒有這個") != categoryIcons["ellipsis"] {
		t.Error("沒有圖示的子類別不是 ellipsis")
	}
}
