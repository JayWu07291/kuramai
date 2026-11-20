package screen_test

import (
	"os/exec"
	"strings"
	"testing"
)

// 登入套件和畫面狀態不 import iPhone 版面，也不 import MyGO：Windows APP 之後直接重用它們（#231 C 節）。
func TestLoginAndScreenStateDoNotImportTheIPhoneLayoutOrMyGO(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "github.com/JayWu07291/kuramai/auth", "github.com/JayWu07291/kuramai/screen").CombinedOutput()
	if err != nil {
		t.Fatalf("go list：%v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.HasPrefix(dep, "github.com/JayWu07291/kuramai/app/") || strings.HasPrefix(dep, "github.com/egoist/mygo") {
			t.Errorf("依賴 %s", dep)
		}
	}
}
