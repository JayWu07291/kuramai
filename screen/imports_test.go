package screen_test

import (
	"os/exec"
	"strings"
	"testing"
)

func TestSharedPackagesDoNotImportTheIPhoneLayoutOrMyGO(t *testing.T) {
	noMyGo := []string{
		"github.com/JayWu07291/kuramai/rates",
		"github.com/JayWu07291/kuramai/ledger/view",
		"github.com/JayWu07291/kuramai/sync",
		"github.com/JayWu07291/kuramai/sync/r2fake",
	}
	out, err := exec.Command("go", append([]string{"list", "-test", "-deps"}, noMyGo...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list：%v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/app/") || strings.HasPrefix(dep, "github.com/egoist/mygo") {
			t.Errorf("非 UI 共享套件不應依賴 %s", dep)
		}
	}

	screenOut, err := exec.Command("go", "list", "-test", "-deps", "github.com/JayWu07291/kuramai/screen").CombinedOutput()
	if err != nil {
		t.Fatalf("go list screen：%v\n%s", err, screenOut)
	}
	for _, dep := range strings.Fields(string(screenOut)) {
		if strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/app/") {
			t.Errorf("screen 不應依賴 %s", dep)
		}
		if dep == "github.com/egoist/mygo" {
			t.Errorf("screen 不應依賴頂層套件 %s", dep)
		}
	}

	directOut, err := exec.Command("go", "list", "-f", `{{join .Imports "\n"}}{{"\n"}}{{join .TestImports "\n"}}{{"\n"}}{{join .XTestImports "\n"}}`, "github.com/JayWu07291/kuramai/screen").CombinedOutput()
	if err != nil {
		t.Fatalf("go list screen imports：%v\n%s", err, directOut)
	}
	for _, imp := range strings.Fields(string(directOut)) {
		if strings.HasPrefix(imp, "github.com/egoist/mygo") && imp != "github.com/egoist/mygo/ui" {
			t.Errorf("screen 只可匯入 github.com/egoist/mygo/ui，不得直接匯入 %s", imp)
		}
	}
}
