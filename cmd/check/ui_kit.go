package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

const (
	uiKitDir    = "app/ios/"
	mygoStyle   = "github.com/egoist/mygo/style"
	mygoUI      = "github.com/egoist/mygo/ui"
	uiKitReason = "照 DESIGN.md 和 kuramai-iPhone/DECISIONS.md 用 app/ios 自繪的元件"
)

var uiKitBanned = map[string]map[string]string{
	mygoStyle: {"Radius": "圓角一律平滑：改用 smoothBox、smoothFill 或 cornerMask，膠囊 capsule、正圓 circle"},
	mygoUI: {
		"Button":    "按鈕改用 pill 或 pillOf",
		"Toggle":    "晶片改用 chip",
		"DateInput": "日期改用 dateField",
	},
}

var uiKitAllowed = map[string]bool{"app/ios/probe_screen.go": true}

func uiKitProblems(path string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var dotted []string
	for _, imp := range file.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			dotted = append(dotted, p)
			continue
		}
		names[name] = p
	}
	var problems []string
	report := func(pos token.Pos, shown, why string) {
		problems = append(problems, fmt.Sprintf("%s:%d: %s：%s", path, fset.Position(pos).Line, shown, why))
	}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if pkg, ok := n.X.(*ast.Ident); ok {
				if why, banned := uiKitBanned[names[pkg.Name]][n.Sel.Name]; banned {
					report(n.Pos(), pkg.Name+"."+n.Sel.Name, why)
				}
			}
			ast.Inspect(n.X, visit)
			return false
		case *ast.Ident:
			for _, p := range dotted {
				if why, banned := uiKitBanned[p][n.Name]; banned {
					report(n.Pos(), n.Name, why)
				}
			}
		}
		return true
	}
	ast.Inspect(file, visit)
	return problems, nil
}

func runUIKit(root string) error {
	files, err := checkutil.RepoFiles(root)
	if err != nil {
		return err
	}
	var problems []string
	for _, f := range files {
		if !strings.HasPrefix(f, uiKitDir) || !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") || uiKitAllowed[f] {
			continue
		}
		src, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			return err
		}
		found, err := uiKitProblems(f, src)
		if err != nil {
			return err
		}
		problems = append(problems, found...)
	}
	if len(problems) > 0 {
		return fmt.Errorf("元件檢查失敗（%s）：\n%s", uiKitReason, strings.Join(problems, "\n"))
	}
	fmt.Println("app/ios 沒有用到 MyGo 預設外觀的元件或圓弧圓角。")
	return nil
}
