package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/screen"
)

func TestViewsHaveNoUntrackedOrStaticEffects(t *testing.T) {
	a, tt := homeShows(t, screen.Home{})
	click(t, tt, "統計")
	click(t, tt, "帳戶")
	click(t, tt, "設定")
	click(t, tt, "首頁")
	click(t, tt, "記一筆")
	useSettings(a, entrySettings())
	tt.Frame()
	hidePad(t, tt)
	click(t, tt, "標籤")
	click(t, tt, "關閉")
	a.showToast("已儲存")
	tt.Frame()
	a.online = false
	a.state.SetSyncState(true, a.state.Sync.State, 2)
	a.state.CloseEntry()
	tt.Frame()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("static effects: %v", s)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned writes: %v", w)
	}
}
