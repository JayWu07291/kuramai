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

func golangciLintCacheDir(envCache string, userCacheDir func() (string, error), tempDir string) (string, error) {
	if envCache != "" {
		return "", nil
	}
	if base, err := userCacheDir(); err == nil && base != "" {
		defaultDir := filepath.Join(base, "golangci-lint")
		if isDirWritable(defaultDir) {
			return "", nil
		}
	}
	fallbackDir := filepath.Join(tempDir, golangciLintFallbackCacheDirName)
	if err := os.MkdirAll(fallbackDir, 0o755); err != nil {
		return "", fmt.Errorf("建立 golangci-lint fallback cache 目錄失敗：%w", err)
	}
	return fallbackDir, nil
}
