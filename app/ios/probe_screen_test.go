package main

import (
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
)

func eventually(t *testing.T, tt *appTester, text string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !tt.HasText(text) {
		if time.Now().After(deadline) {
			t.Fatalf("沒有出現 %q：texts %q", text, tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
}

func openProbe(t *testing.T) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	a.about.channel = "test"
	a.native, a.nativeErr = iosnative.New()
	tt := tester(a)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked signal reads: %v", u)
		}
		if s := tt.StaticEffects(); len(s) > 0 {
			t.Errorf("static effects: %v", s)
		}
	})
	click(t, tt, "設定")
	click(t, tt, "原生能力檢查")
	return a, tt
}

func TestSettingsShowsTheNativeProbeOnlyInTheTestChannel(t *testing.T) {
	a := offlineApp(t)
	a.about.channel = "prod"
	tt := tester(a)
	click(t, tt, "設定")
	if tt.HasText("原生能力檢查") {
		t.Errorf("正式版顯示了原生能力檢查")
	}
}

func TestTheProbeRunsSQLiteInTheDataDirectory(t *testing.T) {
	_, tt := openProbe(t)
	wantTexts(t, tt, "原生能力檢查", "SQLite", "尚未執行")
	tap(t, tt, "執行 SQLite")
	eventually(t, tt, "通過")
}

func TestNativeChecksSayUnsupportedOffTheIPhone(t *testing.T) {
	_, tt := openProbe(t)
	tap(t, tt, "執行 排除 iCloud 備份")
	eventually(t, tt, "失敗")
	found := false
	for _, s := range tt.Texts() {
		if strings.Contains(s, "unsupported") {
			found = true
		}
	}
	if !found {
		t.Errorf("沒有說明不支援：texts %q", tt.Texts())
	}
}

func TestTheProbeGoesBackToSettings(t *testing.T) {
	_, tt := openProbe(t)
	click(t, tt, "返回")
	wantTexts(t, tt, "設定")
	if tt.HasText("尚未執行") {
		t.Errorf("返回後還在檢查頁")
	}
}
