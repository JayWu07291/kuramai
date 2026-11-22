package syncer_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/syncer"
)

func TestTodayIsTheDateInTaiwan(t *testing.T) {
	for now, want := range map[string]string{
		"2026-10-31T15:59:59Z":      "2026-10-31",
		"2026-10-31T16:00:00Z":      "2026-11-01",
		"2026-10-31T20:00:00-07:00": "2026-11-01",
	} {
		at, err := time.Parse(time.RFC3339, now)
		if err != nil {
			t.Fatal(err)
		}
		s := syncer.New(syncer.Config{Now: func() time.Time { return at }})
		if got := s.Today(); got != want {
			t.Errorf("%s：今天是 %s，要 %s", now, got, want)
		}
	}
}
