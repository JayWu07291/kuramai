package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const (
	baselinePath = "scripts/layout-test-baseline.json"
	testGlob     = "app/ios/*_test.go"
)

type violation struct {
	Line int
	Text string
}

type baseline map[string][]string

func violations(path string, src []byte) ([]violation, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Error: func(error) {}}
	_, _ = conf.Check("main", fset, []*ast.File{file}, info)
	var found []violation
	report := func(node ast.Node) {
		found = append(found, violation{Line: fset.Position(node.Pos()).Line, Text: source(fset, node)})
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tainted := stateValues(fn.Body, info)
		var reported []*ast.BlockStmt
		inReported := func(n ast.Node) bool {
			return slices.ContainsFunc(reported, func(b *ast.BlockStmt) bool { return b.Pos() <= n.Pos() && n.End() <= b.End() })
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.IfStmt:
				if readsState(n.Cond, tainted) {
					report(ifHeader(n))
					reported = append(reported, n.Body)
				}
			case *ast.CallExpr:
				if isFailure(n) && !inReported(n) && slices.ContainsFunc(n.Args, func(arg ast.Expr) bool { return readsState(arg, tainted) }) {
					report(n)
				}
			}
			return true
		})
	}
	return found, nil
}

func ifHeader(n *ast.IfStmt) ast.Node {
	if n.Init == nil {
		return n.Cond
	}
	return &ast.IfStmt{If: n.If, Init: n.Init, Cond: n.Cond, Body: &ast.BlockStmt{}}
}

func isFailure(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if recv, ok := sel.X.(*ast.Ident); !ok || recv.Name != "t" {
		return false
	}
	switch sel.Sel.Name {
	case "Error", "Errorf", "Fatal", "Fatalf":
		return true
	}
	return false
}

func stateValues(body *ast.BlockStmt, info *types.Info) taint {
	tainted := taint{info: info, objects: map[types.Object]bool{}}
	for changed := true; changed; {
		changed = false
		mark := func(lhs []*ast.Ident) {
			for _, id := range lhs {
				obj := tainted.object(id)
				if obj != nil && !tainted.objects[obj] {
					tainted.objects[obj] = true
					changed = true
				}
			}
		}
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				if slices.ContainsFunc(n.Rhs, func(e ast.Expr) bool { return readsState(e, tainted) }) {
					var ids []*ast.Ident
					for _, l := range n.Lhs {
						if id, ok := l.(*ast.Ident); ok {
							ids = append(ids, id)
						}
					}
					mark(ids)
				}
			case *ast.ValueSpec:
				if slices.ContainsFunc(n.Values, func(e ast.Expr) bool { return readsState(e, tainted) }) {
					mark(n.Names)
				}
			}
			return true
		})
	}
	return tainted
}

type taint struct {
	info    *types.Info
	objects map[types.Object]bool
}

func (t taint) object(id *ast.Ident) types.Object {
	if obj := t.info.Defs[id]; obj != nil {
		return obj
	}
	return t.info.Uses[id]
}

func readsState(expr ast.Expr, tainted taint) bool {
	found := false
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		if found {
			return false
		}
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if recv, ok := n.X.(*ast.Ident); ok && recv.Name == "a" && n.Sel.Name == "state" {
				found = true
				return false
			}
			ast.Inspect(n.X, visit)
			return false
		case *ast.KeyValueExpr:
			ast.Inspect(n.Value, visit)
			return false
		case *ast.Ident:
			if obj := tainted.object(n); obj != nil && tainted.objects[obj] {
				found = true
			}
		}
		return true
	}
	ast.Inspect(expr, visit)
	return found
}

func source(fset *token.FileSet, node ast.Node) string {
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, node); err != nil {
		return fmt.Sprintf("%T", node)
	}
	text := strings.Join(strings.Fields(buf.String()), " ")
	return strings.TrimSuffix(text, " { }")
}

func fingerprint(v violation) string {
	sum := sha256.Sum256([]byte(v.Text))
	return hex.EncodeToString(sum[:])[:12]
}

func remove(from []string, hashes []string) []string {
	left := slices.Clone(from)
	for _, h := range hashes {
		if i := slices.Index(left, h); i >= 0 {
			left = slices.Delete(left, i, i+1)
		}
	}
	return left
}

func compare(base baseline, current map[string][]violation) (added map[string][]violation, removed map[string]int) {
	added, removed = map[string][]violation{}, map[string]int{}
	files := map[string]bool{}
	for f := range base {
		files[f] = true
	}
	for f := range current {
		files[f] = true
	}
	for f := range files {
		budget := slices.Clone(base[f])
		for _, v := range current[f] {
			h := fingerprint(v)
			if i := slices.Index(budget, h); i >= 0 {
				budget = slices.Delete(budget, i, i+1)
			} else {
				added[f] = append(added[f], v)
			}
		}
		if len(budget) > 0 {
			removed[f] = len(budget)
		}
	}
	return added, removed
}

func hashes(vs []violation) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, fingerprint(v))
	}
	sort.Strings(out)
	return out
}

func lowered(base baseline, current map[string][]violation) baseline {
	next := baseline{}
	for f, allowed := range base {
		kept := remove(allowed, remove(allowed, hashes(current[f])))
		sort.Strings(kept)
		if len(kept) > 0 {
			next[f] = kept
		}
	}
	return next
}

func baselineFrom(current map[string][]violation) baseline {
	b := baseline{}
	for f, vs := range current {
		if len(vs) > 0 {
			b[f] = hashes(vs)
		}
	}
	return b
}

func formatBaseline(b baseline) string {
	if len(b) == 0 {
		return "{}\n"
	}
	files := make([]string, 0, len(b))
	for f := range b {
		files = append(files, f)
	}
	sort.Strings(files)
	lines := make([]string, 0, len(files))
	for _, f := range files {
		name, _ := json.Marshal(f)
		list, _ := json.Marshal(b[f])
		lines = append(lines, fmt.Sprintf("  %s: %s", name, list))
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n}\n"
}

func scan(paths []string, read func(string) ([]byte, error)) (map[string][]violation, error) {
	found := map[string][]violation{}
	for _, p := range paths {
		src, err := read(p)
		if err != nil {
			return nil, err
		}
		vs, err := violations(p, src)
		if err != nil {
			return nil, err
		}
		if len(vs) > 0 {
			found[filepath.ToSlash(p)] = vs
		}
	}
	return found, nil
}

func total(b baseline) int {
	n := 0
	for _, hs := range b {
		n += len(hs)
	}
	return n
}

func run(args []string) error {
	paths, err := filepath.Glob(testGlob)
	if err != nil {
		return err
	}
	current, err := scan(paths, os.ReadFile)
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "--list" {
		for _, f := range sortedKeys(current) {
			for _, v := range current[f] {
				fmt.Printf("%s:%d\t%s\n", f, v.Line, v.Text)
			}
		}
		return nil
	}
	raw, err := os.ReadFile(baselinePath)
	if err != nil {
		return err
	}
	var base baseline
	if err := json.Unmarshal(raw, &base); err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "--update" {
		next := lowered(base, current)
		fmt.Printf("baseline：%d → %d 處\n", total(base), total(next))
		return os.WriteFile(baselinePath, []byte(formatBaseline(next)), 0o644)
	}
	added, removed := compare(base, current)
	if len(added) > 0 {
		var lines []string
		for _, f := range sortedKeys(added) {
			for _, v := range added[f] {
				lines = append(lines, fmt.Sprintf("%s:%d\t%s", f, v.Line, v.Text))
			}
		}
		return fmt.Errorf("這些斷言比較 a.state 的值，不在 %s 裡。版面測試只檢查畫面畫出的東西和點擊到達的呼叫（docs/agents/testing.md）：\n%s", baselinePath, strings.Join(lines, "\n"))
	}
	if len(removed) > 0 {
		var lines []string
		for _, f := range sortedKeys(removed) {
			lines = append(lines, fmt.Sprintf("%s：少了 %d 處", f, removed[f]))
		}
		return fmt.Errorf("這些檔案比較 a.state 的斷言變少了。執行 `go run ./cmd/layoutcheck --update`，從 %s 移除：\n%s", baselinePath, strings.Join(lines, "\n"))
	}
	fmt.Printf("比較 a.state 的斷言 %d 處，都在 baseline 裡。\n", total(base))
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
