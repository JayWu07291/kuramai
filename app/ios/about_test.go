package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 這個測試也確認上游 v0.10.0 的 ui.NewTester 能在 CI 的 ubuntu 執行（#232）。
func TestAboutShowsVersionAndBuildNumber(t *testing.T) {
	a := about{version: "0.1.0", build: "12", worker: "https://kuramai-test.azabu-mai.workers.dev"}
	tt := ui.NewTester(a.view, 402, 874)
	if !tt.HasText("版本 0.1.0（build 12）") {
		t.Errorf("texts %q", tt.Texts())
	}
}
