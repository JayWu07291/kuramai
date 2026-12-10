package screen_test

import (
	"os/exec"
	"strings"
	"testing"
)

func TestSharedPackagesDoNotImportTheIPhoneLayoutOrMyGO(t *testing.T) {
	out, err := exec.Command("go", "list", "-test", "-deps", "github.com/JayWu07291/kuramai/rates", "github.com/JayWu07291/kuramai/screen", "github.com/JayWu07291/kuramai/ledger/view", "github.com/JayWu07291/kuramai/sync", "github.com/JayWu07291/kuramai/sync/r2fake").CombinedOutput()
	if err != nil {
		t.Fatalf("go list：%v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/app/") || strings.HasPrefix(dep, "github.com/egoist/mygo") {
			t.Errorf("依賴 %s", dep)
		}
	}
}
