package main

import (
	"fmt"
	"os"
	"path/filepath"
)

const golangciLintFallbackCacheDirName = "kuramai-golangci-lint-cache"

func isDirWritable(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".kuramai-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	closeErr := f.Close()
	removeErr := os.Remove(name)
	return closeErr == nil && removeErr == nil
}

func golangciLintCacheDir(lookupEnv func(string) (string, bool), userCacheDir func() (string, error), tempDir string) (string, func(), error) {
	return resolveGolangciLintCacheDir(lookupEnv, userCacheDir, tempDir, isDirWritable, os.MkdirTemp)
}

func resolveGolangciLintCacheDir(
	lookupEnv func(string) (string, bool),
	userCacheDir func() (string, error),
	tempDir string,
	writable func(string) bool,
	mkdirTemp func(string, string) (string, error),
) (string, func(), error) {
	noop := func() {}
	if _, ok := lookupEnv("GOLANGCI_LINT_CACHE"); ok {
		return "", noop, nil
	}
	if base, err := userCacheDir(); err == nil && base != "" {
		defaultDir := filepath.Join(base, "golangci-lint")
		if writable(defaultDir) {
			return "", noop, nil
		}
	}
	fallbackDir := filepath.Join(tempDir, golangciLintFallbackCacheDirName)
	if writable(fallbackDir) {
		return fallbackDir, noop, nil
	}
	privateDir, err := mkdirTemp(tempDir, golangciLintFallbackCacheDirName+"-*")
	if err != nil {
		return "", nil, fmt.Errorf("golangci-lint fallback cache 目錄無法寫入：%s：%w", fallbackDir, err)
	}
	if !writable(privateDir) {
		_ = os.RemoveAll(privateDir)
		return "", nil, fmt.Errorf("golangci-lint fallback cache 目錄無法寫入：%s", privateDir)
	}
	cleanup := func() {
		_ = os.RemoveAll(privateDir)
	}
	return privateDir, cleanup, nil
}

func golangciLintCommand(bin, cacheDir string) (name string, args []string, extraEnv []string) {
	if cacheDir != "" {
		extraEnv = []string{"GOLANGCI_LINT_CACHE=" + cacheDir}
	}
	if bin != "" {
		return bin, []string{"run", "./..."}, extraEnv
	}
	return "go", []string{"tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."}, extraEnv
}
