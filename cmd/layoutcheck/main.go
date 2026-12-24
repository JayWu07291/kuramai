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

type sourceFile struct {
	path string
	src  []byte
}

type parsedFile struct {
	path string
	file *ast.File
}

type pkgKey struct {
	dir  string
	name string
}

type valueKind uint8

const (
	kindNone valueKind = iota
	kindState
	kindApp
)

type aliasDef struct {
	file *ast.File
	expr ast.Expr
}

type pkgVarSpec struct {
	file *ast.File
	spec *ast.ValueSpec
}

func violations(path string, src []byte) ([]violation, error) {
	found, err := violationsInFiles([]sourceFile{{path: path, src: src}})
	if err != nil {
		return nil, err
	}
	return found[filepath.ToSlash(path)], nil
}

func violationsInFiles(files []sourceFile) (map[string][]violation, error) {
	fset := token.NewFileSet()
	byPkg := map[pkgKey][]parsedFile{}
	var pkgOrder []pkgKey
	for _, sf := range files {
		file, err := parser.ParseFile(fset, sf.path, sf.src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		key := pkgKey{dir: filepath.Dir(sf.path), name: file.Name.Name}
		if _, ok := byPkg[key]; !ok {
			pkgOrder = append(pkgOrder, key)
		}
		byPkg[key] = append(byPkg[key], parsedFile{path: sf.path, file: file})
	}
	found := map[string][]violation{}
	for _, key := range pkgOrder {
		group := byPkg[key]
		astFiles := make([]*ast.File, len(group))
		for i, pf := range group {
			astFiles[i] = pf.file
		}
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
		conf := types.Config{Error: func(error) {}}
		_, _ = conf.Check(key.name, fset, astFiles, info)
		ctx := collectPkgContext(astFiles, info)
		for _, pf := range group {
			vs := fileViolations(fset, pf.file, ctx)
			if len(vs) > 0 {
				found[filepath.ToSlash(pf.path)] = vs
			}
		}
	}
	return found, nil
}

func fileViolations(fset *token.FileSet, file *ast.File, ctx pkgContext) []violation {
	var found []violation
	report := func(node ast.Node) {
		found = append(found, violation{Line: fset.Position(node.Pos()).Line, Text: source(fset, node)})
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tainted := stateValues(file, fn, ctx)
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
	return found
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

type pkgContext struct {
	info        *types.Info
	screenPkgs  map[*ast.File]map[string]bool
	aliases     map[types.Object]aliasDef
	stateObjs   map[types.Object]bool
	appObjs     map[types.Object]bool
	stateFields map[types.Object]bool
	appFields   map[types.Object]bool
	funcReturns map[types.Object][]valueKind
}

func collectPkgContext(files []*ast.File, info *types.Info) pkgContext {
	ctx := pkgContext{
		info:        info,
		screenPkgs:  map[*ast.File]map[string]bool{},
		aliases:     map[types.Object]aliasDef{},
		stateObjs:   map[types.Object]bool{},
		appObjs:     map[types.Object]bool{},
		stateFields: map[types.Object]bool{},
		appFields:   map[types.Object]bool{},
		funcReturns: map[types.Object][]valueKind{},
	}
	for _, file := range files {
		ctx.screenPkgs[file] = screenPackages(file)
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || !ts.Assign.IsValid() {
				return true
			}
			if obj := info.Defs[ts.Name]; obj != nil {
				ctx.aliases[obj] = aliasDef{file: file, expr: ts.Type}
			}
			return true
		})
	}
	var pkgVars []pkgVarSpec
	for _, file := range files {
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
				switch ctx.kindOfType(file, f.Type) {
				case kindState:
					markField(ctx.stateFields)
				case kindApp:
					markField(ctx.appFields)
				}
				if kinds, ok := ctx.funcResultKinds(file, f.Type); ok {
					for _, name := range f.Names {
						if obj := info.Defs[name]; obj != nil {
							ctx.funcReturns[obj] = kinds
						}
					}
				}
			}
			return true
		})
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Type.Results == nil {
					continue
				}
				obj := info.Defs[decl.Name]
				if obj == nil {
					continue
				}
				if kinds, any := ctx.resultKinds(file, decl.Type.Results); any {
					ctx.funcReturns[obj] = kinds
				}
			case *ast.GenDecl:
				if decl.Tok != token.VAR {
					continue
				}
				for _, spec := range decl.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						pkgVars = append(pkgVars, pkgVarSpec{file: file, spec: vs})
					}
				}
			}
		}
	}
	for _, pv := range pkgVars {
		if pv.spec.Type == nil {
			continue
		}
		tainted := taint{ctx: ctx, file: pv.file, objects: ctx.stateObjs, apps: ctx.appObjs, funcReturns: ctx.funcReturns}
		tainted.markKindIdents(ctx.kindOfType(pv.file, pv.spec.Type), pv.spec.Names)
		if kinds, ok := ctx.funcResultKinds(pv.file, pv.spec.Type); ok {
			tainted.markFuncReturnIdents(kinds, pv.spec.Names)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, pv := range pkgVars {
			tainted := taint{ctx: ctx, file: pv.file, objects: ctx.stateObjs, apps: ctx.appObjs, funcReturns: ctx.funcReturns}
			if tainted.markFromValues(pv.spec.Names, pv.spec.Values) {
				changed = true
			}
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

func (c pkgContext) object(id *ast.Ident) types.Object {
	if obj := c.info.Defs[id]; obj != nil {
		return obj
	}
	return c.info.Uses[id]
}

func (c pkgContext) isScreenPkg(file *ast.File, id *ast.Ident) bool {
	if !c.screenPkgs[file][id.Name] {
		return false
	}
	if obj := c.info.Uses[id]; obj != nil {
		_, ok := obj.(*types.PkgName)
		return ok
	}
	return true
}

func (c pkgContext) kindOfType(file *ast.File, expr ast.Expr) valueKind {
	return c.kindOfTypeSeen(file, expr, nil)
}

func (c pkgContext) kindOfTypeSeen(file *ast.File, expr ast.Expr, seen map[types.Object]bool) valueKind {
	switch e := unwrapType(expr).(type) {
	case *ast.SelectorExpr:
		if e.Sel.Name != "App" {
			return kindNone
		}
		pkg, ok := e.X.(*ast.Ident)
		if ok && c.isScreenPkg(file, pkg) {
			return kindState
		}
	case *ast.Ident:
		if obj := c.object(e); obj != nil {
			if alias, ok := c.aliases[obj]; ok {
				if seen[obj] {
					return kindNone
				}
				if seen == nil {
					seen = map[types.Object]bool{}
				}
				seen[obj] = true
				return c.kindOfTypeSeen(alias.file, alias.expr, seen)
			}
		}
		if e.Name == "app" {
			return kindApp
		}
	}
	return kindNone
}

func (c pkgContext) funcResultKinds(file *ast.File, expr ast.Expr) ([]valueKind, bool) {
	return c.funcResultKindsSeen(file, expr, nil)
}

func (c pkgContext) funcResultKindsSeen(file *ast.File, expr ast.Expr, seen map[types.Object]bool) ([]valueKind, bool) {
	switch e := unwrapType(expr).(type) {
	case *ast.FuncType:
		return c.resultKinds(file, e.Results)
	case *ast.Ident:
		if obj := c.object(e); obj != nil {
			if alias, ok := c.aliases[obj]; ok {
				if seen[obj] {
					return nil, false
				}
				if seen == nil {
					seen = map[types.Object]bool{}
				}
				seen[obj] = true
				return c.funcResultKindsSeen(alias.file, alias.expr, seen)
			}
		}
	}
	return nil, false
}

func (c pkgContext) resultKinds(file *ast.File, results *ast.FieldList) ([]valueKind, bool) {
	if results == nil {
		return nil, false
	}
	var kinds []valueKind
	any := false
	for _, f := range results.List {
		k := c.kindOfType(file, f.Type)
		count := len(f.Names)
		if count == 0 {
			count = 1
		}
		for range count {
			kinds = append(kinds, k)
			if k != kindNone {
				any = true
			}
		}
	}
	return kinds, any
}

func stateValues(file *ast.File, fn *ast.FuncDecl, ctx pkgContext) taint {
	objects := map[types.Object]bool{}
	for obj := range ctx.stateObjs {
		objects[obj] = true
	}
	apps := map[types.Object]bool{}
	for obj := range ctx.appObjs {
		apps[obj] = true
	}
	funcReturns := map[types.Object][]valueKind{}
	for obj, kinds := range ctx.funcReturns {
		funcReturns[obj] = kinds
	}
	tainted := taint{ctx: ctx, file: file, objects: objects, apps: apps, funcReturns: funcReturns}
	seedFields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			tainted.markKindIdents(ctx.kindOfType(file, f.Type), f.Names)
			if kinds, ok := ctx.funcResultKinds(file, f.Type); ok {
				tainted.markFuncReturnIdents(kinds, f.Names)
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
				tainted.markKindIdents(ctx.kindOfType(file, n.Type), n.Names)
				if kinds, ok := ctx.funcResultKinds(file, n.Type); ok {
					tainted.markFuncReturnIdents(kinds, n.Names)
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
	ctx         pkgContext
	file        *ast.File
	objects     map[types.Object]bool
	apps        map[types.Object]bool
	funcReturns map[types.Object][]valueKind
}

func (t taint) object(id *ast.Ident) types.Object {
	return t.ctx.object(id)
}

func (t taint) markIdent(dst map[types.Object]bool, id *ast.Ident) bool {
	obj := t.object(id)
	if obj != nil && !dst[obj] {
		dst[obj] = true
		return true
	}
	return false
}

func (t taint) markKind(k valueKind, id *ast.Ident) bool {
	switch k {
	case kindState:
		return t.markIdent(t.objects, id)
	case kindApp:
		return t.markIdent(t.apps, id)
	default:
		return false
	}
}

func (t taint) markKindIdents(k valueKind, ids []*ast.Ident) bool {
	changed := false
	for _, id := range ids {
		if t.markKind(k, id) {
			changed = true
		}
	}
	return changed
}

func (t taint) markFuncReturn(id *ast.Ident, kinds []valueKind) bool {
	obj := t.object(id)
	if obj == nil || len(kinds) == 0 {
		return false
	}
	if _, exists := t.funcReturns[obj]; exists {
		return false
	}
	t.funcReturns[obj] = kinds
	return true
}

func (t taint) markFuncReturnIdents(kinds []valueKind, ids []*ast.Ident) bool {
	changed := false
	for _, id := range ids {
		if t.markFuncReturn(id, kinds) {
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
			if kinds := t.returnKinds(call); kinds != nil {
				for i, l := range lhs {
					id, ok := l.(*ast.Ident)
					if !ok || i >= len(kinds) {
						continue
					}
					if t.markKind(kinds[i], id) {
						changed = true
					}
				}
				return changed
			}
		}
	}
	if len(lhs) == len(rhs) {
		for i, r := range rhs {
			id, ok := lhs[i].(*ast.Ident)
			if !ok {
				continue
			}
			if kinds := t.exprFuncReturns(r); kinds != nil {
				if t.markFuncReturn(id, kinds) {
					changed = true
				}
			} else if t.isAppExpr(r) {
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

func (t taint) exprFuncReturns(expr ast.Expr) []valueKind {
	for expr != nil {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
		case *ast.FuncLit:
			if kinds, ok := t.ctx.resultKinds(t.file, e.Type.Results); ok {
				return kinds
			}
			return nil
		case *ast.Ident:
			if obj := t.object(e); obj != nil {
				return t.funcReturns[obj]
			}
			return nil
		case *ast.SelectorExpr:
			if obj := t.ctx.info.Uses[e.Sel]; obj != nil {
				return t.funcReturns[obj]
			}
			return nil
		case *ast.TypeAssertExpr:
			if kinds, ok := t.ctx.funcResultKinds(t.file, e.Type); ok {
				return kinds
			}
			return nil
		default:
			return nil
		}
	}
	return nil
}

func (t taint) returnKinds(call *ast.CallExpr) []valueKind {
	return t.exprFuncReturns(call.Fun)
}

func (t taint) singleReturnKind(call *ast.CallExpr) valueKind {
	kinds := t.returnKinds(call)
	if len(kinds) != 1 {
		return kindNone
	}
	return kinds[0]
}

func (t taint) isScreenNew(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "New" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && t.ctx.isScreenPkg(t.file, pkg)
}

func (t taint) isNewOf(call *ast.CallExpr, want valueKind) bool {
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "new" || len(call.Args) != 1 {
		return false
	}
	return t.ctx.kindOfType(t.file, call.Args[0]) == want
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
			obj := t.object(e)
			if obj != nil {
				if t.objects[obj] {
					return false
				}
				if t.apps[obj] {
					return true
				}
			}
			return e.Name == "a"
		case *ast.CompositeLit:
			return t.ctx.kindOfType(t.file, e.Type) == kindApp
		case *ast.CallExpr:
			return t.isNewOf(e, kindApp) || t.singleReturnKind(e) == kindApp
		case *ast.TypeAssertExpr:
			return t.ctx.kindOfType(t.file, e.Type) == kindApp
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
			if tainted.isScreenNew(n) || tainted.isNewOf(n, kindState) {
				found = true
				return false
			}
			if kinds := tainted.returnKinds(n); kinds != nil {
				if slices.Contains(kinds, kindState) {
					found = true
				}
				return false
			}
		case *ast.CompositeLit:
			switch tainted.ctx.kindOfType(tainted.file, n.Type) {
			case kindState:
				found = true
				return false
			case kindApp:
				return false
			}
		case *ast.TypeAssertExpr:
			if tainted.ctx.kindOfType(tainted.file, n.Type) == kindState {
				found = true
				return false
			}
		case *ast.SelectorExpr:
			if tainted.isStateField(n.Sel) {
				found = true
				return false
			}
			if tainted.isAppExpr(n.X) {
				if n.Sel.Name == "state" {
					found = true
				}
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
	files := make([]sourceFile, 0, len(paths))
	for _, p := range paths {
		src, err := read(p)
		if err != nil {
			return nil, err
		}
		files = append(files, sourceFile{path: p, src: src})
	}
	return violationsInFiles(files)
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
