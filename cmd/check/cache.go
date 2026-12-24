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

func golangciLintCacheDir(lookupEnv func(string) (string, bool), userCacheDir func() (string, error), tempDir string) (string, error) {
	return resolveGolangciLintCacheDir(lookupEnv, userCacheDir, tempDir, isDirWritable)
}

func resolveGolangciLintCacheDir(lookupEnv func(string) (string, bool), userCacheDir func() (string, error), tempDir string, writable func(string) bool) (string, error) {
	if _, ok := lookupEnv("GOLANGCI_LINT_CACHE"); ok {
		return "", nil
	}
	if base, err := userCacheDir(); err == nil && base != "" {
		defaultDir := filepath.Join(base, "golangci-lint")
		if writable(defaultDir) {
			return "", nil
		}
	}
	fallbackDir := filepath.Join(tempDir, golangciLintFallbackCacheDirName)
	if !writable(fallbackDir) {
		return "", fmt.Errorf("golangci-lint fallback cache 目錄無法寫入：%s", fallbackDir)
	}
	return fallbackDir, nil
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
