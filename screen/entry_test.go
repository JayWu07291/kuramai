package screen_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

const today = "2026-11-12"

func entryApp(t *testing.T) *screen.App {
	t.Helper()
	reads := syncer.New(syncer.Config{
		BaseURL:  fakeworker.New(t).URL,
		HTTP:     http.DefaultClient,
		CacheDir: t.TempDir(),
		Now:      func() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) },
		Sleep:    func(context.Context, time.Duration) error { return nil },
		Actor:    "iphone",
	})
	a := screen.New(true, true, today, screen.Preferences{})
	a.OpenEntry(today)
	s, err := reads.ReadSettings(t.Context())
	a.EntrySettingsRead(s, err)
	if a.Entry == nil || !a.EntrySettings.Loaded {
		t.Fatalf("記一筆沒有讀到設定：%v", err)
	}
	return &a
}

func TestSwitchingTheKindClearsTheItem(t *testing.T) {
	for _, kind := range []rules.Kind{rules.KindIncome, rules.KindTransfer} {
		t.Run(string(kind), func(t *testing.T) {
			a := entryApp(t)
			a.Entry.Item = "拉麵"
			a.Entry.ChooseKind(kind)
			if got := a.Entry.Item; got != "" {
				t.Errorf("切到 %s 後，品項 %q", kind, got)
			}
		})
	}
}
