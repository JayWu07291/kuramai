package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

func repoRootOrFatal(t *testing.T) string {
	t.Helper()
	root, err := checkutil.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

const allowedKubaiIconsPR255Replace = "replace github.com/kubai087/kubai-icons/packages/mygo => github.com/sunny0826/kubai-icons/packages/mygo v0.28.1-0.20261217102912-3b0616686650"

func TestGoModAndMyGOPinning(t *testing.T) {
	root := repoRootOrFatal(t)
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	allowedCount := 0
	for line := range strings.Lines(src) {
		trimmed := strings.TrimSpace(line)
		if !regexp.MustCompile(`^replace\b`).MatchString(trimmed) {
			continue
		}
		if trimmed != allowedKubaiIconsPR255Replace {
			t.Errorf("go.mod 不得含未核准的 replace 指令：%s", trimmed)
			continue
		}
		allowedCount++
	}
	if allowedCount > 1 {
		t.Errorf("go.mod 的核准 replace 指令重複出現 %d 次", allowedCount)
	}
	req := regexp.MustCompile(`github\.com/egoist/mygo\s+(\S+)`).FindStringSubmatch(src)
	if req == nil || !regexp.MustCompile(`^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`).MatchString(req[1]) {
		t.Errorf("MyGO 版本格式不符：%v", req)
	}
	if !regexp.MustCompile(`(?m)^\s*tool\s+github\.com/egoist/mygo/cmd/mygo\s*$`).MatchString(src) {
		t.Error("go.mod 缺少 tool github.com/egoist/mygo/cmd/mygo")
	}
}

func TestIOSConfigAndScreenStrings(t *testing.T) {
	root := repoRootOrFatal(t)
	raw, err := os.ReadFile(filepath.Join(root, "app/ios/mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Name       string   `json:"name"`
		URLSchemes []string `json:"urlSchemes"`
		IOS        struct {
			InfoPlist map[string]any `json:"infoPlist"`
		} `json:"ios"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[\x20-\x7e]+$`).MatchString(cfg.Name) {
		t.Errorf("app/ios/mygo.json 的 name 必須是純 ASCII，收到 %q", cfg.Name)
	}
	if len(cfg.URLSchemes) == 0 {
		t.Error("app/ios/mygo.json 必須保留 urlSchemes 供捷徑記帳")
	}
	camDesc, _ := cfg.IOS.InfoPlist["NSCameraUsageDescription"].(string)
	if strings.TrimSpace(camDesc) == "" {
		t.Error("app/ios/mygo.json 必須設定非空的 NSCameraUsageDescription")
	}

	reBrowser := regexp.MustCompile(`\b(Safari|Chrome|Firefox|Edge)\b`)
	for _, dir := range []string{"app/ios", "screen"} {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := e.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(root, dir, name))
			if err != nil {
				t.Fatal(err)
			}
			for _, piece := range goStringPieces(string(b)) {
				if reBrowser.MatchString(piece.text) {
					t.Errorf("%s/%s 畫面字串含瀏覽器品牌名稱：%s", dir, name, piece.text)
				}
			}
		}
	}
}

func TestWorktreesExcludedAndGlossarySynced(t *testing.T) {
	root := repoRootOrFatal(t)
	repoGo, err := os.ReadFile(filepath.Join(root, "internal/checkutil/repo.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(repoGo), ".claude/worktrees/") {
		t.Error("internal/checkutil/repo.go 必須排除 .claude/worktrees/")
	}

	glossary, err := os.ReadFile(filepath.Join(root, glossaryPath))
	if err != nil {
		t.Fatal(err)
	}
	listRaw, err := os.ReadFile(filepath.Join(root, avoidWordsListPath))
	if err != nil {
		t.Fatal(err)
	}
	var fromJSON []string
	if err := json.Unmarshal(listRaw, &fromJSON); err != nil {
		t.Fatal(err)
	}
	fromGlossary := extractAvoidWords(string(glossary))
	if !slices.Equal(fromJSON, fromGlossary) {
		t.Errorf("%s 與 %s 不同步\njson: %v\nglossary: %v", avoidWordsListPath, glossaryPath, fromJSON, fromGlossary)
	}
}

func TestToolsDoNotReferenceDeletedDocs(t *testing.T) {
	root := repoRootOrFatal(t)
	reDocPath := regexp.MustCompile(`\b(docs/agents/[a-z0-9-]+\.md|CODING_STANDARDS\.md)\b`)
	err := filepath.WalkDir(filepath.Join(root, "cmd"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		for _, m := range reDocPath.FindAllString(string(b), -1) {
			if _, statErr := os.Stat(filepath.Join(root, m)); statErr != nil {
				t.Errorf("%s 引用不存在的文件 %s", rel, m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func skillLinkProblems(root string) []string {
	const link = ".claude/skills"
	const target = "../.agents/skills"
	full := filepath.Join(root, link)
	info, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{link + " 不存在"}
		}
		return []string{err.Error()}
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return []string{link + " 不是 symlink"}
	}
	got, err := os.Readlink(full)
	if err != nil {
		return []string{err.Error()}
	}
	got = filepath.ToSlash(got)
	if got != target {
		return []string{link + " 指向 " + got + "，應該指向 " + target}
	}
	return nil
}

func TestClaudeSkillsSymlink(t *testing.T) {
	root := repoRootOrFatal(t)
	if probs := skillLinkProblems(root); len(probs) > 0 {
		t.Errorf("repo symlink 問題：%v", probs)
	}

	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, ".claude/skills/a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if probs := skillLinkProblems(tmp); !slices.Equal(probs, []string{".claude/skills 不是 symlink"}) {
		t.Errorf("dir check = %v", probs)
	}

	empty := t.TempDir()
	if probs := skillLinkProblems(empty); !slices.Equal(probs, []string{".claude/skills 不存在"}) {
		t.Errorf("missing check = %v", probs)
	}
}

func TestGolangciRules(t *testing.T) {
	root := repoRootOrFatal(t)
	tmp := t.TempDir()
	impure := "import (\n\t\"database/sql\"\n\t\"net/http\"\n\t\"os\"\n\t\"time\"\n)\n\nvar _ = sql.ErrNoRows\nvar _ = http.MethodGet\nvar _ = os.Getenv\nvar _ = time.Since\n\nfunc Now() time.Time {\n\treturn time.Now()\n}\n"
	appBanned := "package main\n\ntype mygoPkg struct{}\nfunc (mygoPkg) NewTabs() {}\nvar mygo mygoPkg\n\ntype uiPkg struct{}\nfunc (uiPkg) AlertDialog() {}\nvar ui uiPkg\n\ntype appHost struct{}\nfunc (appHost) OnDidBecomeActive() {}\n\nfunc Bad(h appHost) {\n\th.OnDidBecomeActive()\n\tmygo.NewTabs()\n\tui.AlertDialog()\n}\n"

	files := map[string]string{
		"go.mod":                 "module example.com/lint\n\ngo 1.27\n",
		"rules/impure.go":        "package rules\n\n" + impure,
		"rules/pure.go":          "package rules\n\nimport \"time\"\n\nfunc Day(t time.Time) time.Time {\n\treturn t.Truncate(24 * time.Hour)\n}\n",
		"rules/impure_test.go":   "package rules\n\n" + strings.Replace(impure, "func Now", "func testNow", 1) + "\nvar _ = testNow\n",
		"screen/impure.go":       "package screen\n\n" + impure,
		"app/ios/banned.go":      appBanned,
		"app/ios/banned_test.go": "package main\n\nfunc testBad(h appHost) {\n\th.OnDidBecomeActive()\n\tmygo.NewTabs()\n\tui.AlertDialog()\n}\n\nvar _ = testBad\n",
	}
	for rel, src := range files {
		full := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfgRaw, err := os.ReadFile(filepath.Join(root, ".golangci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".golangci.yml"), cfgRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	var cmd *exec.Cmd
	if bin := os.Getenv("GOLANGCI_LINT"); bin != "" {
		cmd = exec.Command(bin, "run", "--allow-parallel-runners", "--output.text.path=stdout", "./...")
	} else {
		cmd = exec.Command("go", "tool", "-modfile="+filepath.Join(root, "tools/go.mod"), "golangci-lint", "run", "--allow-parallel-runners", "--output.text.path=stdout", "./...")
	}
	cmd.Dir = tmp
	out, _ := cmd.Output()
	reDiag := regexp.MustCompile(`^([\w/\\.]+):\d+:\d+: .*\((\w+)\)$`)
	var found []string
	for line := range strings.Lines(string(out)) {
		if m := reDiag.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			found = append(found, filepath.ToSlash(m[1])+" "+m[2])
		}
	}
	sort.Strings(found)

	want := []string{
		"app/ios/banned.go forbidigo",
		"app/ios/banned.go forbidigo",
		"app/ios/banned.go forbidigo",
		"rules/impure.go depguard",
		"rules/impure.go depguard",
		"rules/impure.go depguard",
		"rules/impure.go forbidigo",
		"rules/impure.go forbidigo",
	}
	if !slices.Equal(found, want) {
		t.Fatalf("golangci findings = %v\nwant = %v\nraw:\n%s", found, want, out)
	}
}

func funcParamNames(ft *ast.FuncType) map[string]bool {
	names := map[string]bool{}
	if ft == nil || ft.Params == nil {
		return names
	}
	for _, field := range ft.Params.List {
		for _, id := range field.Names {
			names[id.Name] = true
		}
	}
	return names
}

func outerChdirProblems(rel string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return nil, err
	}
	var problems []string
	var visit func(node ast.Node, inLit bool, ownParams map[string]bool)
	visit = func(node ast.Node, inLit bool, ownParams map[string]bool) {
		if node == nil {
			return
		}
		switch n := node.(type) {
		case *ast.FuncDecl:
			ast.Inspect(n.Body, func(child ast.Node) bool {
				if child == n.Body {
					return true
				}
				if lit, ok := child.(*ast.FuncLit); ok {
					visit(lit, true, funcParamNames(lit.Type))
					return false
				}
				return true
			})
		case *ast.FuncLit:
			ast.Inspect(n.Body, func(child ast.Node) bool {
				if child == n.Body {
					return true
				}
				if inner, ok := child.(*ast.FuncLit); ok {
					visit(inner, true, funcParamNames(inner.Type))
					return false
				}
				call, ok := child.(*ast.CallExpr)
				if !ok || !inLit {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Chdir" {
					return true
				}
				recv, ok := sel.X.(*ast.Ident)
				if !ok || recv.Name == "os" || ownParams[recv.Name] {
					return true
				}
				pos := fset.Position(call.Pos())
				problems = append(problems, fmt.Sprintf("%s:%d：%s.Chdir 捕獲外層 testing.T，請把子測試的 t *testing.T 當參數傳入，避免 Windows 清理 TempDir 時被工作目錄鎖定", rel, pos.Line, recv.Name))
				return true
			})
		default:
			ast.Inspect(node, func(child ast.Node) bool {
				if child == node {
					return true
				}
				if decl, ok := child.(*ast.FuncDecl); ok {
					visit(decl, false, nil)
					return false
				}
				return true
			})
		}
	}
	visit(file, false, nil)
	return problems, nil
}

func TestSubtestChdirUsesOwnTestingT(t *testing.T) {
	root := repoRootOrFatal(t)
	files, err := checkutil.RepoFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range files {
		if !strings.HasSuffix(rel, "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		probs, err := outerChdirProblems(rel, src)
		if err != nil {
			t.Fatalf("%s：%v", rel, err)
		}
		for _, p := range probs {
			t.Error(p)
		}
	}

	pastMistake := []byte(`package main
import "testing"
func TestPast(t *testing.T) {
	prefix := func(a string) string { t.Chdir(a); return "" }
	t.Run("sub", func(t *testing.T) {
		_ = prefix(t.TempDir())
	})
}
`)
	probs, err := outerChdirProblems("past_test.go", pastMistake)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 1 {
		t.Fatalf("應抓到 1 處外層 t.Chdir，得到 %v", probs)
	}

	fixed := []byte(`package main
import "testing"
func TestFixed(t *testing.T) {
	prefix := func(t *testing.T, a string) string { t.Chdir(a); return "" }
	t.Run("sub", func(t *testing.T) {
		_ = prefix(t, t.TempDir())
	})
}
`)
	probs, err = outerChdirProblems("fixed_test.go", fixed)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 0 {
		t.Fatalf("修正後應為 0 處，得到 %v", probs)
	}
}
