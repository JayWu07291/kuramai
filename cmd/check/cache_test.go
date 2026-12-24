package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func envUnset(string) (string, bool) {
	return "", false
}

func envSetTo(value string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		if key == "GOLANGCI_LINT_CACHE" {
			return value, true
		}
		return "", false
	}
}

func TestGolangciLintCacheDir_RespectsExplicitEnv(t *testing.T) {
	calledUserCache := false
	userCacheDir := func() (string, error) {
		calledUserCache = true
		return t.TempDir(), nil
	}
	tempDir := t.TempDir()

	got, cleanup, err := golangciLintCacheDir(envSetTo("/explicit/cache"), userCacheDir, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cleanup()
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

func TestGolangciLintCacheDir_RespectsExplicitEmptyEnv(t *testing.T) {
	calledUserCache := false
	userCacheDir := func() (string, error) {
		calledUserCache = true
		return t.TempDir(), nil
	}
	tempDir := t.TempDir()

	t.Setenv("GOLANGCI_LINT_CACHE", "")
	got, cleanup, err := golangciLintCacheDir(os.LookupEnv, userCacheDir, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cleanup()
	if got != "" {
		t.Fatalf("got %q, want empty string", got)
	}
	if calledUserCache {
		t.Fatalf("userCacheDir should not be called when GOLANGCI_LINT_CACHE is explicitly empty")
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

	got, cleanup, err := golangciLintCacheDir(envUnset, func() (string, error) { return cacheRoot, nil }, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cleanup()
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

	got, cleanup, err := golangciLintCacheDir(envUnset, func() (string, error) { return cacheRoot, nil }, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cleanup()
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

	got, cleanup, err := golangciLintCacheDir(envUnset, func() (string, error) { return "", errors.New("no home") }, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cleanup()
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

func TestGolangciLintCacheDir_UnwritableSharedFallbackUsesPrivateTempDirAndCleansUp(t *testing.T) {
	tempDir := t.TempDir()
	fallbackDir := filepath.Join(tempDir, "kuramai-golangci-lint-cache")
	if err := os.MkdirAll(fallbackDir, 0o755); err != nil {
		t.Fatalf("mkdir fallback: %v", err)
	}

	var probed []string
	got, cleanup, err := resolveGolangciLintCacheDir(
		envUnset,
		func() (string, error) { return "", errors.New("no home") },
		tempDir,
		func(dir string) bool {
			probed = append(probed, dir)
			return dir != fallbackDir
		},
		os.MkdirTemp,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == fallbackDir || filepath.Dir(got) != tempDir || !strings.HasPrefix(filepath.Base(got), "kuramai-golangci-lint-cache-") {
		t.Fatalf("got %q, want private temp dir under %q", got, tempDir)
	}
	if !reflect.DeepEqual(probed, []string{fallbackDir, got}) {
		t.Fatalf("probed %v, want [%s %s]", probed, fallbackDir, got)
	}
	if info, err := os.Stat(got); err != nil || !info.IsDir() {
		t.Fatalf("private dir missing or not dir: info=%v err=%v", info, err)
	}
	cleanup()
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Fatalf("private dir should be removed by cleanup, stat err = %v", err)
	}
	if _, err := os.Stat(fallbackDir); err != nil {
		t.Fatalf("shared fallback dir should remain untouched, stat err = %v", err)
	}
}

func TestGolangciLintCacheDir_BlockedSharedFallbackUsesPrivateTempDirAndCleansUp(t *testing.T) {
	tempDir := t.TempDir()
	blocker := filepath.Join(tempDir, "kuramai-golangci-lint-cache")
	if err := os.WriteFile(blocker, []byte("blocked"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}

	got, cleanup, err := golangciLintCacheDir(envUnset, func() (string, error) { return "", errors.New("no home") }, tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == blocker || filepath.Dir(got) != tempDir || !strings.HasPrefix(filepath.Base(got), "kuramai-golangci-lint-cache-") {
		t.Fatalf("got %q, want private temp dir under %q", got, tempDir)
	}
	cleanup()
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Fatalf("private dir should be removed by cleanup, stat err = %v", err)
	}
}

func TestGolangciLintCacheDir_UnwritableTempDirReturnsError(t *testing.T) {
	parent := t.TempDir()
	blockedTempDir := filepath.Join(parent, "blocked-temp")
	if err := os.WriteFile(blockedTempDir, []byte("blocked"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}

	_, cleanup, err := golangciLintCacheDir(envUnset, func() (string, error) { return "", errors.New("no home") }, blockedTempDir)
	if err == nil {
		if cleanup != nil {
			cleanup()
		}
		t.Fatalf("expected error when tempDir is blocked")
	}
}

func TestGolangciLintCacheDir_UnwritablePrivateTempDirCleansUpAndReturnsError(t *testing.T) {
	tempDir := t.TempDir()
	var created string

	_, _, err := resolveGolangciLintCacheDir(
		envUnset,
		func() (string, error) { return "", errors.New("no home") },
		tempDir,
		func(string) bool { return false },
		func(dir, pattern string) (string, error) {
			d, mkErr := os.MkdirTemp(dir, pattern)
			created = d
			return d, mkErr
		},
	)
	if err == nil {
		t.Fatalf("expected error when private temp dir is unwritable")
	}
	if created == "" {
		t.Fatalf("expected mkdirTemp to be called")
	}
	if _, err := os.Stat(created); !os.IsNotExist(err) {
		t.Fatalf("unwritable private dir should be cleaned up, stat err = %v", err)
	}
}

func TestGolangciLintCommand(t *testing.T) {
	cases := []struct {
		name     string
		bin      string
		cacheDir string
		wantName string
		wantArgs []string
		wantEnv  []string
	}{
		{
			name:     "go tool without cache override",
			wantName: "go",
			wantArgs: []string{"tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."},
		},
		{
			name:     "go tool with fallback cache",
			cacheDir: "/tmp/kuramai-golangci-lint-cache",
			wantName: "go",
			wantArgs: []string{"tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."},
			wantEnv:  []string{"GOLANGCI_LINT_CACHE=/tmp/kuramai-golangci-lint-cache"},
		},
		{
			name:     "custom binary without cache override",
			bin:      "/usr/local/bin/golangci-lint",
			wantName: "/usr/local/bin/golangci-lint",
			wantArgs: []string{"run", "./..."},
		},
		{
			name:     "custom binary with fallback cache",
			bin:      "/usr/local/bin/golangci-lint",
			cacheDir: "/tmp/kuramai-golangci-lint-cache",
			wantName: "/usr/local/bin/golangci-lint",
			wantArgs: []string{"run", "./..."},
			wantEnv:  []string{"GOLANGCI_LINT_CACHE=/tmp/kuramai-golangci-lint-cache"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotName, gotArgs, gotEnv := golangciLintCommand(tc.bin, tc.cacheDir)
			if gotName != tc.wantName {
				t.Errorf("name = %q, want %q", gotName, tc.wantName)
			}
			if !reflect.DeepEqual(gotArgs, tc.wantArgs) {
				t.Errorf("args = %q, want %q", gotArgs, tc.wantArgs)
			}
			if !reflect.DeepEqual(gotEnv, tc.wantEnv) {
				t.Errorf("extraEnv = %q, want %q", gotEnv, tc.wantEnv)
			}
		})
	}
}
