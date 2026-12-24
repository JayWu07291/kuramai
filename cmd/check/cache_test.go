package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestGolangciLintCacheDir_RespectsExplicitEnv(t *testing.T) {
	calledUserCache := false
	userCacheDir := func() (string, error) {
		calledUserCache = true
		return t.TempDir(), nil
	}
	tempDir := t.TempDir()

	got, err := golangciLintCacheDir("/explicit/cache", userCacheDir, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Fatalf("got %q, want empty string", got)
	}
	if calledUserCache {
		t.Fatalf("userCacheDir should not be called when GOLANGCI_LINT_CACHE is set")
	}
	if _, err := os.Stat(filepath.Join(tempDir, "kuramai-golangci-lint-cache")); !os.IsNotExist(err) {
		t.Fatalf("fallback dir should not be created, stat err = %v", err)
	}
}

func TestGolangciLintCacheDir_UnwritableDefaultFallsBackToTempDir(t *testing.T) {
	cacheRoot := t.TempDir()
	blocker := filepath.Join(cacheRoot, "golangci-lint")
	if err := os.WriteFile(blocker, []byte("blocked"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	tempDir := t.TempDir()

	got, err := golangciLintCacheDir("", func() (string, error) { return cacheRoot, nil }, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(tempDir, "kuramai-golangci-lint-cache")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("fallback dir missing: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("fallback path is not a directory")
	}
}

func TestGolangciLintCacheDir_WritableDefaultReturnsNoOverrideWithoutLeftovers(t *testing.T) {
	cacheRoot := t.TempDir()
	tempDir := t.TempDir()

	got, err := golangciLintCacheDir("", func() (string, error) { return cacheRoot, nil }, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Fatalf("got %q, want empty string", got)
	}
	entries, err := os.ReadDir(filepath.Join(cacheRoot, "golangci-lint"))
	if err != nil {
		t.Fatalf("read default cache dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("leftover files in default cache dir: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(tempDir, "kuramai-golangci-lint-cache")); !os.IsNotExist(err) {
		t.Fatalf("fallback dir should not be created, stat err = %v", err)
	}
}

func TestGolangciLintCacheDir_UserCacheDirErrorFallsBackToTempDir(t *testing.T) {
	tempDir := t.TempDir()

	got, err := golangciLintCacheDir("", func() (string, error) { return "", errors.New("no home") }, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(tempDir, "kuramai-golangci-lint-cache")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("fallback dir missing: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("fallback path is not a directory")
	}
}
