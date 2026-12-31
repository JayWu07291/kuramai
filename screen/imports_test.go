package screen_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func goList(t *testing.T, args ...string) []string {
	t.Helper()
	out, err := exec.Command("go", append([]string{"list"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list %v：%v\n%s", args, err, out)
	}
	return strings.Fields(string(out))
}

func TestSharedPackagesDoNotImportTheIPhoneLayoutOrMyGO(t *testing.T) {
	noMyGo := []string{
		"github.com/JayWu07291/kuramai/rules",
		"github.com/JayWu07291/kuramai/rates",
		"github.com/JayWu07291/kuramai/ledger/view",
		"github.com/JayWu07291/kuramai/sync",
		"github.com/JayWu07291/kuramai/sync/r2fake",
		"github.com/JayWu07291/kuramai/reconcile",
	}
	for _, dep := range goList(t, append([]string{"-test", "-deps"}, noMyGo...)...) {
		if strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/app/") || strings.HasPrefix(dep, "github.com/egoist/mygo") {
			t.Errorf("非 UI 共享套件不應依賴 %s", dep)
		}
	}

	for _, dep := range goList(t, "-test", "-deps", "github.com/JayWu07291/kuramai/reconcile") {
		if dep == "github.com/JayWu07291/kuramai/ledger" || strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/ledger/") {
			t.Errorf("reconcile 不得碰帳本檔案，不應依賴 %s", dep)
		}
	}

	for _, dep := range goList(t, "-test", "-deps", "github.com/JayWu07291/kuramai/ledger") {
		if strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/app/") ||
			dep == "github.com/JayWu07291/kuramai/screen" ||
			dep == "github.com/egoist/mygo/ui" ||
			strings.HasPrefix(dep, "github.com/egoist/mygo/ui/") {
			t.Errorf("ledger 不應依賴 UI 套件 %s", dep)
		}
	}

	for _, imp := range goList(t, "-f", `{{join .Imports "\n"}}{{"\n"}}{{join .TestImports "\n"}}{{"\n"}}{{join .XTestImports "\n"}}`, "github.com/JayWu07291/kuramai/ledger") {
		if strings.HasPrefix(imp, "github.com/egoist/mygo") && imp != "github.com/egoist/mygo/plugins/sqlite" {
			t.Errorf("ledger 只可匯入 github.com/egoist/mygo/plugins/sqlite，不得直接匯入 %s", imp)
		}
	}

	for _, dep := range goList(t, "-test", "-deps", "github.com/JayWu07291/kuramai/screen") {
		if strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/app/") {
			t.Errorf("screen 不應依賴 %s", dep)
		}
		if dep == "github.com/egoist/mygo" {
			t.Errorf("screen 不應依賴頂層套件 %s", dep)
		}
	}

	for _, imp := range goList(t, "-f", `{{join .Imports "\n"}}{{"\n"}}{{join .TestImports "\n"}}{{"\n"}}{{join .XTestImports "\n"}}`, "github.com/JayWu07291/kuramai/screen") {
		if strings.HasPrefix(imp, "github.com/egoist/mygo") && imp != "github.com/egoist/mygo/ui" {
			t.Errorf("screen 只可匯入 github.com/egoist/mygo/ui，不得直接匯入 %s", imp)
		}
	}
}

func TestCLIProtocolDependsOnlyOnTheStandardLibrary(t *testing.T) {
	const pkg = "github.com/JayWu07291/kuramai/cliproto"
	deps := goList(t, "-test", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", pkg)
	if !slices.Contains(deps, pkg) {
		t.Fatalf("go list 沒有列出 %s：%v", pkg, deps)
	}
	for _, dep := range deps {
		if !strings.HasPrefix(dep, pkg) && !strings.HasPrefix(dep, "["+pkg) {
			t.Errorf("cliproto 只可依賴 Go 標準庫，不得依賴 %s", dep)
		}
	}
}
