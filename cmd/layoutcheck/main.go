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
	baselinePath = "cmd/layoutcheck/baseline.json"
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
	ctx := collectFileContext(file, info)
	var found []violation
	report := func(node ast.Node) {
		found = append(found, violation{Line: fset.Position(node.Pos()).Line, Text: source(fset, node)})
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tainted := stateValues(fn, ctx)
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

func screenPackages(file *ast.File) map[string]bool {
	pkgs := map[string]bool{}
	for _, imp := range file.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		if path == "screen" || strings.HasSuffix(path, "/screen") {
			name := "screen"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name != "_" && name != "." {
				pkgs[name] = true
			}
		}
	}
	if len(pkgs) == 0 {
		pkgs["screen"] = true
	}
	return pkgs
}

type fileContext struct {
	info         *types.Info
	screenPkgs   map[string]bool
	stateObjs    map[types.Object]bool
	appObjs      map[types.Object]bool
	stateFields  map[types.Object]bool
	appFields    map[types.Object]bool
	stateReturns map[types.Object][]bool
	appReturns   map[types.Object][]bool
}

func collectFileContext(file *ast.File, info *types.Info) fileContext {
	ctx := fileContext{
		info:         info,
		screenPkgs:   screenPackages(file),
		stateObjs:    map[types.Object]bool{},
		appObjs:      map[types.Object]bool{},
		stateFields:  map[types.Object]bool{},
		appFields:    map[types.Object]bool{},
		stateReturns: map[types.Object][]bool{},
		appReturns:   map[types.Object][]bool{},
	}
	ast.Inspect(file, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		for _, f := range st.Fields.List {
			markField := func(dst map[types.Object]bool) {
				for _, name := range f.Names {
					if obj := info.Defs[name]; obj != nil {
						dst[obj] = true
					}
				}
				if len(f.Names) == 0 {
					switch u := unwrapType(f.Type).(type) {
					case *ast.SelectorExpr:
						if obj := info.Defs[u.Sel]; obj != nil {
							dst[obj] = true
						}
					case *ast.Ident:
						if obj := info.Defs[u]; obj != nil {
							dst[obj] = true
						}
					}
				}
			}
			if ctx.isScreenAppType(f.Type) {
				markField(ctx.stateFields)
			} else if isAppType(f.Type) {
				markField(ctx.appFields)
			}
		}
		return true
	})
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Type.Results == nil {
			continue
		}
		obj := info.Defs[fn.Name]
		if obj == nil {
			continue
		}
		if flags, any := resultMatches(fn.Type.Results, ctx.isScreenAppType); any {
			ctx.stateReturns[obj] = flags
		}
		if flags, any := resultMatches(fn.Type.Results, isAppType); any {
			ctx.appReturns[obj] = flags
		}
	}
	tainted := taint{ctx: ctx, objects: ctx.stateObjs, apps: ctx.appObjs}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if vs.Type != nil {
				if ctx.isScreenAppType(vs.Type) {
					tainted.markIdents(tainted.objects, vs.Names)
				} else if isAppType(vs.Type) {
					tainted.markIdents(tainted.apps, vs.Names)
				}
			}
			tainted.markFromValues(vs.Names, vs.Values)
		}
	}
	return ctx
}

func unwrapType(expr ast.Expr) ast.Expr {
	for expr != nil {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
		case *ast.StarExpr:
			expr = e.X
		default:
			return expr
		}
	}
	return nil
}

func isAppType(expr ast.Expr) bool {
	id, ok := unwrapType(expr).(*ast.Ident)
	return ok && id.Name == "app"
}

func (c fileContext) isScreenPkg(id *ast.Ident) bool {
	if !c.screenPkgs[id.Name] {
		return false
	}
	if obj := c.info.Uses[id]; obj != nil {
		_, ok := obj.(*types.PkgName)
		return ok
	}
	return true
}

func (c fileContext) isScreenAppType(expr ast.Expr) bool {
	sel, ok := unwrapType(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "App" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && c.isScreenPkg(pkg)
}

func resultMatches(results *ast.FieldList, match func(ast.Expr) bool) ([]bool, bool) {
	var flags []bool
	any := false
	for _, f := range results.List {
		m := match(f.Type)
		count := len(f.Names)
		if count == 0 {
			count = 1
		}
		for range count {
			flags = append(flags, m)
			if m {
				any = true
			}
		}
	}
	return flags, any
}

func stateValues(fn *ast.FuncDecl, ctx fileContext) taint {
	objects := map[types.Object]bool{}
	for obj := range ctx.stateObjs {
		objects[obj] = true
	}
	apps := map[types.Object]bool{}
	for obj := range ctx.appObjs {
		apps[obj] = true
	}
	tainted := taint{ctx: ctx, objects: objects, apps: apps}
	seedFields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			if ctx.isScreenAppType(f.Type) {
				tainted.markIdents(tainted.objects, f.Names)
			} else if isAppType(f.Type) {
				tainted.markIdents(tainted.apps, f.Names)
			}
		}
	}
	seedFields(fn.Recv)
	seedFields(fn.Type.Params)
	seedFields(fn.Type.Results)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			seedFields(n.Type.Params)
			seedFields(n.Type.Results)
		case *ast.ValueSpec:
			if n.Type != nil {
				if ctx.isScreenAppType(n.Type) {
					tainted.markIdents(tainted.objects, n.Names)
				} else if isAppType(n.Type) {
					tainted.markIdents(tainted.apps, n.Names)
				}
			}
		}
		return true
	})
	for changed := true; changed; {
		changed = false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				if tainted.markFromAssign(n.Lhs, n.Rhs) {
					changed = true
				}
			case *ast.ValueSpec:
				if tainted.markFromValues(n.Names, n.Values) {
					changed = true
				}
			case *ast.RangeStmt:
				if readsState(n.X, tainted) {
					if id, ok := n.Key.(*ast.Ident); ok && tainted.markIdent(tainted.objects, id) {
						changed = true
					}
					if id, ok := n.Value.(*ast.Ident); ok && tainted.markIdent(tainted.objects, id) {
						changed = true
					}
				}
			}
			return true
		})
	}
	return tainted
}

type taint struct {
	ctx     fileContext
	objects map[types.Object]bool
	apps    map[types.Object]bool
}

func (t taint) object(id *ast.Ident) types.Object {
	if obj := t.ctx.info.Defs[id]; obj != nil {
		return obj
	}
	return t.ctx.info.Uses[id]
}

func (t taint) markIdent(dst map[types.Object]bool, id *ast.Ident) bool {
	obj := t.object(id)
	if obj != nil && !dst[obj] {
		dst[obj] = true
		return true
	}
	return false
}

func (t taint) markIdents(dst map[types.Object]bool, ids []*ast.Ident) bool {
	changed := false
	for _, id := range ids {
		if t.markIdent(dst, id) {
			changed = true
		}
	}
	return changed
}

func (t taint) markFromValues(names []*ast.Ident, values []ast.Expr) bool {
	lhs := make([]ast.Expr, len(names))
	for i, name := range names {
		lhs[i] = name
	}
	return t.markFromAssign(lhs, values)
}

func (t taint) markFromAssign(lhs []ast.Expr, rhs []ast.Expr) bool {
	changed := false
	if len(rhs) == 1 {
		if call, ok := rhs[0].(*ast.CallExpr); ok {
			stateFlags := t.stateReturnFlags(call)
			appFlags := t.appReturnFlags(call)
			if stateFlags != nil || appFlags != nil {
				for i, l := range lhs {
					id, ok := l.(*ast.Ident)
					if !ok {
						continue
					}
					if i < len(stateFlags) && stateFlags[i] && t.markIdent(t.objects, id) {
						changed = true
					}
					if i < len(appFlags) && appFlags[i] && t.markIdent(t.apps, id) {
						changed = true
					}
				}
				if !t.callInputsReadState(call) {
					return changed
				}
			}
		}
	}
	if len(lhs) == len(rhs) {
		for i, r := range rhs {
			id, ok := lhs[i].(*ast.Ident)
			if !ok {
				continue
			}
			if t.isAppExpr(r) {
				if t.markIdent(t.apps, id) {
					changed = true
				}
			} else if readsState(r, t) {
				if t.markIdent(t.objects, id) {
					changed = true
				}
			}
		}
		return changed
	}
	if slices.ContainsFunc(rhs, func(e ast.Expr) bool { return readsState(e, t) }) {
		for _, l := range lhs {
			if id, ok := l.(*ast.Ident); ok && t.markIdent(t.objects, id) {
				changed = true
			}
		}
	}
	return changed
}

func (t taint) callTarget(call *ast.CallExpr) types.Object {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return t.ctx.info.Uses[fun]
	case *ast.SelectorExpr:
		return t.ctx.info.Uses[fun.Sel]
	}
	return nil
}

func (t taint) stateReturnFlags(call *ast.CallExpr) []bool {
	obj := t.callTarget(call)
	if obj == nil {
		return nil
	}
	return t.ctx.stateReturns[obj]
}

func (t taint) appReturnFlags(call *ast.CallExpr) []bool {
	obj := t.callTarget(call)
	if obj == nil {
		return nil
	}
	return t.ctx.appReturns[obj]
}

func (t taint) callInputsReadState(call *ast.CallExpr) bool {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && readsState(sel.X, t) {
		return true
	}
	return slices.ContainsFunc(call.Args, func(arg ast.Expr) bool { return readsState(arg, t) })
}

func (t taint) isScreenNew(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "New" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && t.ctx.isScreenPkg(pkg)
}

func (t taint) isNewOf(call *ast.CallExpr, match func(ast.Expr) bool) bool {
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "new" || len(call.Args) != 1 {
		return false
	}
	return match(call.Args[0])
}

func (t taint) isStateField(sel *ast.Ident) bool {
	obj := t.ctx.info.Uses[sel]
	return obj != nil && t.ctx.stateFields[obj]
}

func (t taint) isAppField(sel *ast.Ident) bool {
	obj := t.ctx.info.Uses[sel]
	return obj != nil && t.ctx.appFields[obj]
}

func (t taint) isAppExpr(expr ast.Expr) bool {
	for expr != nil {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
		case *ast.UnaryExpr:
			if e.Op != token.AND {
				return false
			}
			expr = e.X
		case *ast.Ident:
			if e.Name == "a" {
				return true
			}
			obj := t.object(e)
			return obj != nil && t.apps[obj]
		case *ast.CompositeLit:
			return isAppType(e.Type)
		case *ast.CallExpr:
			return t.isNewOf(e, isAppType) || t.appReturnFlags(e) != nil
		case *ast.TypeAssertExpr:
			return isAppType(e.Type)
		case *ast.SelectorExpr:
			return e.Sel.Name == "app" || t.isAppField(e.Sel)
		default:
			return false
		}
	}
	return false
}

func readsState(expr ast.Expr, tainted taint) bool {
	found := false
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		if found {
			return false
		}
		switch n := n.(type) {
		case *ast.CallExpr:
			if tainted.isScreenNew(n) || tainted.isNewOf(n, tainted.ctx.isScreenAppType) || tainted.stateReturnFlags(n) != nil {
				found = true
				return false
			}
		case *ast.CompositeLit:
			if tainted.ctx.isScreenAppType(n.Type) {
				found = true
				return false
			}
		case *ast.TypeAssertExpr:
			if tainted.ctx.isScreenAppType(n.Type) {
				found = true
				return false
			}
		case *ast.SelectorExpr:
			if n.Sel.Name == "state" && tainted.isAppExpr(n.X) {
				found = true
				return false
			}
			if tainted.isStateField(n.Sel) {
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
		return fmt.Errorf("這些斷言比較 screen.App 狀態，不在 %s 裡。版面測試只檢查畫面畫出的東西和點擊到達的呼叫：\n%s", baselinePath, strings.Join(lines, "\n"))
	}
	if len(removed) > 0 {
		var lines []string
		for _, f := range sortedKeys(removed) {
			lines = append(lines, fmt.Sprintf("%s：少了 %d 處", f, removed[f]))
		}
		return fmt.Errorf("這些檔案比較 screen.App 狀態的斷言變少了。執行 `go run ./cmd/layoutcheck --update`，從 %s 移除：\n%s", baselinePath, strings.Join(lines, "\n"))
	}
	fmt.Printf("比較 screen.App 狀態的斷言 %d 處，都在 baseline 裡。\n", total(base))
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
