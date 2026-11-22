package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func TestOnlyGoingFromOfflineToOnlineCountsAsComingOnline(t *testing.T) {
	a := screen.New(true, true, "2026-11-12", screen.Preferences{})
	for i, step := range []struct{ online, came bool }{{true, false}, {false, false}, {false, false}, {true, true}, {true, false}} {
		if got := a.CameOnline(step.online); got != step.came {
			t.Errorf("第 %d 次變化（連線 %v）：恢復連線是 %v，要 %v", i+1, step.online, got, step.came)
		}
	}
}

func TestFailedAccountsReadWaitsForTheUserToRetry(t *testing.T) {
	a := screen.New(true, true, "2026-11-12", screen.Preferences{})
	if !a.Accounts.NeedsRead() {
		t.Fatal("新的帳戶頁不需要讀取")
	}
	a.AccountsCached(syncer.Accounts{}, false)
	a.AccountsLoading()
	a.AccountsRead(syncer.Accounts{}, errors.New("連不上"))
	if a.Accounts.NeedsRead() {
		t.Error("讀取失敗後又需要讀取：版面每次畫帳戶頁都會再讀")
	}
}
