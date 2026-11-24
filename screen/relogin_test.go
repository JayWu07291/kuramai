package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func expiredInAugust(t *testing.T, dir string) *screen.App {
	t.Helper()
	a := newApp(screen.LoadPreferences(dir))
	a.KeepPreferences(saveTo(dir))
	a.ShowMonth("2026-08")
	a.HomeRead("2026-08", syncer.Month{}, auth.ErrLoginRequired)
	if a.Phase != screen.PhaseRelogin {
		t.Fatalf("階段 %v，要重新登入", a.Phase)
	}
	return a
}

func TestAfterLoggingInAgainTheHomeShowsTheMonthItShowedBefore(t *testing.T) {
	a := expiredInAugust(t, t.TempDir())
	a.AuthStarted()
	a.LoginFinished(nil)
	if a.Month != "2026-08" {
		t.Errorf("重新登入後看 %s，要 2026-08", a.Month)
	}
}

func TestAnAppClosedWhileLoggingInAgainReturnsToTheMonthAfterLogin(t *testing.T) {
	dir := t.TempDir()
	expiredInAugust(t, dir)
	reopened := screen.New(false, true, today, screen.LoadPreferences(dir))
	reopened.KeepPreferences(saveTo(dir))
	reopened.AuthStarted()
	reopened.LoginFinished(nil)
	if reopened.Month != "2026-08" {
		t.Errorf("重開並登入後看 %s，要 2026-08", reopened.Month)
	}
	if p := screen.LoadPreferences(dir); p.ReloginMonth != "" {
		t.Errorf("登入後還記著 %s", p.ReloginMonth)
	}
}

func TestAnAppOpenedWithAValidLoginShowsThisMonth(t *testing.T) {
	dir := t.TempDir()
	expiredInAugust(t, dir)
	reopened := screen.New(true, true, today, screen.LoadPreferences(dir))
	reopened.KeepPreferences(saveTo(dir))
	if reopened.Month != "2026-11" {
		t.Errorf("打開後看 %s，要 2026-11", reopened.Month)
	}
}
