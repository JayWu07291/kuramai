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
	for _, imp := range file.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		names[name] = p
	}
	var problems []string
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if why, banned := uiKitBanned[names[pkg.Name]][sel.Sel.Name]; banned {
			problems = append(problems, fmt.Sprintf("%s:%d: %s.%s：%s", path, fset.Position(sel.Pos()).Line, pkg.Name, sel.Sel.Name, why))
		}
		return true
	})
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
