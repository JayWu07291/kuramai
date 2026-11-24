package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func TestASendAnsweredUpdateRequiredShowsUpdateRequired(t *testing.T) {
	a, s, _ := queuedHome(t, t.TempDir())
	entrySent(a, s, save(t, a), 0, syncer.ErrUpdateRequired)
	if !a.UpdateRequired {
		t.Error("畫面狀態不是需要更新")
	}
}

func TestASendAnsweredUpdateRequiredLeavesTheTransactionQueued(t *testing.T) {
	a, s, q := queuedHome(t, t.TempDir())
	entrySent(a, s, save(t, a), 0, syncer.ErrUpdateRequired)
	if r := row(t, a, "晚餐"); !r.Queued || len(a.Failed()) != 0 || q.Len() != 1 {
		t.Errorf("列 %+v、送出失敗 %d 筆、佇列 %d 項", r, len(a.Failed()), q.Len())
	}
}

func TestAReadAnsweredUpdateRequiredShowsUpdateRequired(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.HomeRead("2026-11", syncer.Month{}, syncer.ErrUpdateRequired)
	if !a.UpdateRequired {
		t.Error("畫面狀態不是需要更新")
	}
}
