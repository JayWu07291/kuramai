package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAboutShowsVersionAndBuildNumber(t *testing.T) {
	a := about{version: "0.1.0", build: "12", worker: "https://kuramai-test.azabu-mai.workers.dev"}
	tt := ui.NewTester(a.view, 402, 874)
	if !tt.HasText("版本 0.1.0（build 12）") {
		t.Errorf("texts %q", tt.Texts())
	}
}
