package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXcrunSubtool(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--sdk", "iphoneos", "swiftc", "-O", "main.swift"}, "swiftc"},
		{[]string{"-sdk", "iphoneos", "--show-sdk-path"}, ""},
		{[]string{"actool", "--compile", "/tmp/out"}, "actool"},
		{[]string{"--toolchain", "default", "/usr/bin/clang", "-v"}, "clang"},
	}
	for _, tc := range cases {
		if got := xcrunSubtool(tc.args); got != tc.want {
			t.Errorf("xcrunSubtool(%v) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestFindRealToolSkipsShimDir(t *testing.T) {
	tmp := t.TempDir()
	shimDir := filepath.Join(tmp, "shim")
	realDir := filepath.Join(tmp, "real")
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "fakebin.exe"
	for _, dir := range []string{shimDir, realDir} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pathEnv := shimDir + string(os.PathListSeparator) + realDir
	got, err := findRealTool(name, pathEnv, shimDir)
	if err != nil {
		t.Fatalf("findRealTool failed: %v", err)
	}
	want := filepath.Join(realDir, name)
	if got != want {
		t.Fatalf("findRealTool = %q, want %q", got, want)
	}
}

func TestPrintReport(t *testing.T) {
	tmp := t.TempDir()
	tracePath := filepath.Join(tmp, "trace.jsonl")
	appendTrace(tracePath, traceEntry{Tool: "xcrun", Subtool: "swiftc", MS: 1200, Args: []string{"--sdk", "iphoneos", "swiftc"}})
	appendTrace(tracePath, traceEntry{Tool: "xcrun", Subtool: "actool", MS: 50, Args: []string{"actool"}})

	outFile, err := os.CreateTemp(tmp, "report-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outFile.Close() }()
	if err := printReport(tracePath, outFile); err != nil {
		t.Fatalf("printReport failed: %v", err)
	}
	b, err := os.ReadFile(outFile.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.Contains(text, "xcrun:swiftc") || !strings.Contains(text, "1200 ms") {
		t.Fatalf("unexpected report:\n%s", text)
	}
}
