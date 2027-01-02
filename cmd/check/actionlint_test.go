package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

func TestFlattenParallelStepsYAML(t *testing.T) {
	t.Parallel()
	src := strings.Join([]string{
		"name: Test",
		"on: workflow_dispatch",
		"jobs:",
		"  build:",
		"    runs-on: ubuntu-latest",
		"    steps:",
		"      - uses: actions/checkout@v7",
		"      - parallel:",
		"          - name: A",
		"            run: echo a",
		"          - name: B",
		"            run: echo b",
		"      - name: After",
		"        run: echo after",
	}, "\n")

	got, changed := flattenParallelStepsYAML(src)
	if !changed {
		t.Fatal("應偵測到 parallel 區塊")
	}
	if strings.Count(got, "\n") != strings.Count(src, "\n") {
		t.Fatalf("展平後行數改變：%d vs %d", strings.Count(got, "\n"), strings.Count(src, "\n"))
	}
	if strings.Contains(got, "- parallel:") {
		t.Fatalf("展平後仍殘留 parallel：\n%s", got)
	}
	if !strings.Contains(got, "      - name: A\n        run: echo a") {
		t.Fatalf("內層步驟縮排不正確：\n%s", got)
	}

	modRoot, err := checkutil.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	wfDir := filepath.Join(tmp, ".github", "workflows")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wfDir, "ok.yml"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runActionlintWithModRoot(tmp, modRoot); err != nil {
		t.Fatalf("合法 parallel workflow 應通過 actionlint：%v\n%s", err, out)
	}

	bad := strings.Replace(src, "run: echo b", "run: echo ${{ steps.missing.outputs.nope }}", 1)
	if err := os.WriteFile(filepath.Join(wfDir, "ok.yml"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runActionlintWithModRoot(tmp, modRoot)
	if err == nil {
		t.Fatal("parallel 內層步驟的無效表達式應被 actionlint 攔下")
	}
	wantPath := filepath.Join(".github", "workflows", "ok.yml")
	if !strings.Contains(out, wantPath) {
		t.Fatalf("錯誤輸出應還原為 %s，實際：\n%s", wantPath, out)
	}
}
