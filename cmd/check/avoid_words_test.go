package main

import (
	"slices"
	"testing"
)

func TestExtractAvoidWordsAndHits(t *testing.T) {
	glossary := "**品項**:\n交易買了什麼。\n_Avoid_: 名稱、標題\n\n**備註**:\n補充說明。\n_Avoid_: 說明、memo\n"
	words := extractAvoidWords(glossary)
	if !slices.Contains(words, "標題") || !slices.Contains(words, "memo") {
		t.Fatalf("words = %v", words)
	}
	if slices.Contains(words, "說明") {
		t.Fatalf("word used elsewhere should be excluded: %v", words)
	}

	goSrc := "package p\nconst a = \"標題\"\nconst b = \"memo only english\"\nconst c = \"備註 memo\"\n"
	hits := avoidHitsIn("p/a.go", goSrc, words)
	if len(hits) != 2 {
		t.Fatalf("hits = %+v, want 2", hits)
	}
	if hits[0].Word != "標題" || hits[0].Line != 2 {
		t.Errorf("hit 0 = %+v", hits[0])
	}
	if hits[1].Word != "memo" || hits[1].Line != 4 {
		t.Errorf("hit 1 = %+v", hits[1])
	}
}
