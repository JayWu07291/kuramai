package main

import (
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	cleanup := setupLinuxScreenFonts()
	code := m.Run()
	cleanup()
	removeHeadlessApp()
	os.Exit(code)
}

func hasChineseFont() bool {
	out, err := exec.Command("fc-list", ":lang=zh").Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

func setupLinuxScreenFonts() func() {
	noop := func() {}
	if runtime.GOOS != "linux" || os.Getenv(screensEnv) == "" || os.Getenv("FONTCONFIG_FILE") != "" {
		return noop
	}
	if hasChineseFont() {
		return noop
	}
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/go-text/typesetting-utils").Output()
	if err != nil {
		return noop
	}
	modDir := strings.TrimSpace(string(out))
	commonDir := filepath.Join(modDir, "opentype", "common")
	collDir := filepath.Join(modDir, "opentype", "collections")
	if _, err := os.Stat(commonDir); err != nil {
		return noop
	}
	tmpDir, err := os.MkdirTemp("", "kuramai-cjk-fc-*")
	if err != nil {
		return noop
	}
	confPath := filepath.Join(tmpDir, "fonts.conf")
	cacheDir := filepath.Join(tmpDir, "cache")
	conf := fmt.Sprintf(`<?xml version="1.0"?>
<!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd">
<fontconfig>
  <dir>%s</dir>
  <dir>%s</dir>
  <dir>/usr/share/fonts</dir>
  <cachedir>%s</cachedir>
</fontconfig>
`, html.EscapeString(commonDir), html.EscapeString(collDir), html.EscapeString(cacheDir))
	if err := os.WriteFile(confPath, []byte(conf), 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return noop
	}
	if err := os.Setenv("FONTCONFIG_FILE", confPath); err != nil {
		_ = os.RemoveAll(tmpDir)
		return noop
	}
	return func() {
		_ = os.RemoveAll(tmpDir)
	}
}

func requireChineseFont(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return
	}
	if !hasChineseFont() {
		t.Fatal("找不到中文字型（fc-list :lang=zh 為空），產出的 PNG 中文會是空白")
	}
}
