package main

import "testing"

func TestADRR15HitsIn(t *testing.T) {
	src := `# 主旨可以有甲、乙與丙

一般段落提到甲與乙，以及丙。
兩個並列項甲、乙不該觸發。
三個並列項用頓號甲、乙、丙必須觸發。
三個並列項用頓號加連接詞甲、乙與丙必須觸發。
三個並列項用頓號加或字` + "`src repo`、`src import` 或 `gh repo`" + `必須觸發。
括號內的引用（沿用 ADR-0001、ADR-0003、ADR-0020）不該觸發。
兩個不同子句各有兩個項：先做甲、乙，再做丙與丁。
甲、乙涉及鎖定。
甲、乙不參與同步。
金額 1,000、2,000 與 3,000 必須觸發。
` + "```markdown\n程式碼區塊內的甲、乙、丙不該觸發。\n```\n"

	hits := adrR15HitsIn(src)
	wantLines := []int{5, 6, 7, 12}
	if len(hits) != len(wantLines) {
		t.Fatalf("hits = %+v, want %d hits on lines %v", hits, len(wantLines), wantLines)
	}
	for i, want := range wantLines {
		if hits[i].Line != want {
			t.Errorf("hit[%d].Line = %d, want %d (%q)", i, hits[i].Line, want, hits[i].Text)
		}
	}
}
