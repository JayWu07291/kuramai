package main

import (
	"strings"
	"testing"
)

func TestUIKitFindsPlainRadiusAndDefaultWidgets(t *testing.T) {
	src := `package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func view() {
	ui.Button("存檔").Style(s.Radius(12))
	ui.Toggle(nil, "現金")
	ui.Text("OK").Style(s.Padding(4))
}
`
	got, err := uiKitProblems("app/ios/view.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"app/ios/view.go:9: ui.Button", "app/ios/view.go:9: s.Radius", "app/ios/view.go:10: ui.Toggle"}
	if len(got) != len(want) {
		t.Fatalf("找到 %q，要 %d 處", got, len(want))
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("第 %d 處是 %q，要以 %q 開頭", i+1, got[i], w)
		}
	}
}

func TestUIKitFindsDotImports(t *testing.T) {
	src := `package main

import . "github.com/egoist/mygo/ui"

func view() {
	Button("存檔")
}
`
	got, err := uiKitProblems("app/ios/view.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "app/ios/view.go:6: Button") {
		t.Errorf("dot import 的 Button 找到 %q，要 1 處", got)
	}
}

func TestUIKitFollowsTheImportName(t *testing.T) {
	src := `package main

import st "github.com/egoist/mygo/style"

var corner = st.Radius(8)
`
	got, err := uiKitProblems("app/ios/view.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Errorf("別名 st 的 Radius 找到 %q，要 1 處", got)
	}
}
