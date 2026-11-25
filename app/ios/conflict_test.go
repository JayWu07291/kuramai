package main

import (
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

func conflictApp(t *testing.T, count int, item, note string, deleted bool) (*app, *ui.Tester) {
	t.Helper()
	a, tt := editing(t, stored(t, expense(nil)), "拉麵")
	a.state.Entry.Press("AC")
	a.state.Entry.Press("2")
	sub, ok := a.state.EntrySave(noon(), a.savePreferences)
	if !ok {
		t.Fatalf("不能儲存：%s", a.state.Entry.Error)
	}
	theirs := stored(t, expense(func(e *rules.Expense) { e.Item, e.Note = item, note }))
	theirs.Version = 2
	if deleted {
		at := "2026-11-12T05:00:00Z"
		theirs.DeletedAt = &at
	}
	a.state.EntrySent(sub.ID, 0, &rules.ConflictError{TxID: theirs.ID, Seen: 1, Current: 2, Theirs: theirs})
	for range count - 1 {
		a.state.OpenEntry(today)
		a.state.EntrySettingsRead(entrySettings(), nil)
		a.state.Entry.Press("8")
		a.state.Entry.ChooseSubcategory("dinner")
		sub, ok := a.state.EntrySave(noon(), a.savePreferences)
		if !ok {
			t.Fatalf("不能儲存：%s", a.state.Entry.Error)
		}
		a.state.EntrySent(sub.ID, 0, &rules.ConflictError{TxID: syncer.TxIDOf(sub.Changes[0]), Seen: 1, Current: 2, Theirs: theirs})
	}
	tt.Frame()
	return a, tt
}

func TestAConflictShowsBothVersionsAndHowManyAreLeft(t *testing.T) {
	_, tt := conflictApp(t, 2, "晚餐", "車站", false)
	wantTexts(t, tt, "衝突", "這台", "別台", "車站", "還有 1 筆要選")
	wantPrefix(t, tt, "備註・不同")
}

func TestKeepingTheirVersionGoesToTheNextConflict(t *testing.T) {
	a, tt := conflictApp(t, 2, "晚餐", "車站", false)
	tap(t, tt, "保留別台的版本")
	tt.Frame()
	noTexts(t, tt, "還有 1 筆要選")
	tap(t, tt, "保留別台的版本")
	tt.Frame()
	if _, ok := a.state.Conflict(); ok {
		t.Error("還有衝突")
	}
	wantTexts(t, tt, "月支出")
}

func TestKeepingMyVersionLeavesTheConflict(t *testing.T) {
	a, tt := conflictApp(t, 1, "晚餐", "車站", false)
	tap(t, tt, "保留這台的版本")
	tt.Frame()
	if _, ok := a.state.Conflict(); ok || a.state.Unsent() != 1 {
		t.Errorf("還有衝突 %v、沒有送出 %d 筆", ok, a.state.Unsent())
	}
}

func TestADeletedVersionCannotBeKeptOverByThisOne(t *testing.T) {
	_, tt := conflictApp(t, 1, "晚餐", "", true)
	wantTexts(t, tt, "別台已刪除這筆交易")
	if info, ok := tt.Access("保留這台的版本"); !ok || !info.Disabled {
		t.Errorf("「保留這台的版本」%+v", info)
	}
}

func TestALongConflictLeavesTheButtonsInReach(t *testing.T) {
	long := strings.Repeat("很長的備註", 120)
	a, tt := conflictApp(t, 1, strings.Repeat("很長的品項", 60), long, false)
	click(t, tt, "保留別台的版本")
	tt.Frame()
	if _, ok := a.state.Conflict(); ok {
		t.Error("按不到「保留別台的版本」")
	}
}

func TestAConflictOfADeleteShowsDeletingThisTransaction(t *testing.T) {
	a, tt := editing(t, stored(t, expense(nil)), "拉麵")
	sub, ok := a.state.EntryDelete()
	if !ok {
		t.Fatalf("不能刪除：%s", a.state.Entry.Error)
	}
	theirs := stored(t, expense(func(e *rules.Expense) { e.Note = "車站" }))
	theirs.Version = 2
	a.state.EntrySent(sub.ID, 0, &rules.ConflictError{TxID: theirs.ID, Seen: 1, Current: 2, Theirs: theirs})
	tt.Frame()
	wantTexts(t, tt, "衝突", "刪除這筆交易", "車站")
	tap(t, tt, "保留這台的版本")
	tt.Frame()
	if _, ok := a.state.Conflict(); ok {
		t.Error("還有衝突")
	}
}
