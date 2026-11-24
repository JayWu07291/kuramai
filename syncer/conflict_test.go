package syncer_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

const lunchID = "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10"

func conflicted(t *testing.T, c rules.Change) (*fakeAPI, *syncer.Sync, *syncer.Queue, string) {
	t.Helper()
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	dir := t.TempDir()
	q := openQueue(t, dir)
	put(t, q, c)
	if err := sendQueue(t, s, q); err != nil {
		t.Fatal(err)
	}
	if items := q.Items(); len(items) != 1 || !items[0].Conflict {
		t.Fatalf("佇列 %+v，要 1 項衝突", items)
	}
	f.takeCommits()
	return f, s, q, dir
}

func TestAnItemWhoseTargetChangedOnAnotherDeviceIsAConflictWithTheirVersion(t *testing.T) {
	_, _, q, _ := conflicted(t, rules.EditTransaction{TxID: dinnerID, Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 0})
	if it := q.Items()[0]; it.Theirs.ID != dinnerID || it.Theirs.Version != 1 {
		t.Errorf("別台的版本 %+v，要晚餐的版本 1", it.Theirs)
	}
}

func TestAConflictDoesNotHoldBackTheItemsAfterIt(t *testing.T) {
	f := newFakeAPI(t)
	q := openQueue(t, t.TempDir())
	put(t, q, rules.EditTransaction{TxID: dinnerID, Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 0})
	next := put(t, q, newTx(t, txB, cashExpense("2026-11-10", 30_000)))
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	if got := commitIDs(f.takeCommits()); !slices.Equal(got, []string{next.ID}) {
		t.Errorf("送出 %v，要只有後面的 %s", got, next.ID)
	}
}

func TestAnEditOfATargetDeletedOnAnotherDeviceIsAConflictThatCanOnlyBeDropped(t *testing.T) {
	_, _, q, _ := conflicted(t, rules.EditTransaction{TxID: lunchID, Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 1})
	it := q.Items()[0]
	if it.Theirs.DeletedAt == nil || it.CanKeepMine() {
		t.Errorf("別台的版本 %+v，要已刪除、不能保留這台的", it.Theirs)
	}
	if _, err := q.KeepMine(lunchID); err == nil || q.Len() != 1 {
		t.Errorf("保留了這台的修改，佇列 %+v", q.Items())
	}
}

func TestADeleteOfATargetDeletedOnAnotherDeviceLeavesTheQueueWithoutAConflict(t *testing.T) {
	f := newFakeAPI(t)
	dir := t.TempDir()
	q := openQueue(t, dir)
	put(t, q, rules.DeleteTransaction{TxID: lunchID, SeenVersion: 1})
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	if q.Len() != 0 || openQueue(t, dir).Len() != 0 || len(f.takeCommits()) != 0 {
		t.Errorf("佇列 %+v，2 台都刪除了，不必再送", q.Items())
	}
}

func TestAnItemWhoseTargetDidNotChangeIsSentAgainWithoutAConflict(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(f.stale(9))
	q := openQueue(t, t.TempDir())
	sub := put(t, q, rules.EditTransaction{TxID: dinnerID, Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 1})
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	if got := commitIDs(f.takeCommits()); !slices.Equal(got, []string{sub.ID, sub.ID}) || q.Len() != 0 {
		t.Errorf("送出 %v、佇列 %+v，要重送 1 次後送出", got, q.Items())
	}
}

func TestKeepingMineSendsTheItemOnTheirVersion(t *testing.T) {
	for name, c := range map[string]rules.Change{
		"修改": rules.EditTransaction{TxID: dinnerID, Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 0},
		"刪除": rules.DeleteTransaction{TxID: dinnerID, SeenVersion: 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, s, q, dir := conflicted(t, c)
			if _, err := q.KeepMine(dinnerID); err != nil {
				t.Fatal(err)
			}
			if it := openQueue(t, dir).Items(); len(it) != 1 || seenOf(it[0].Change) != 1 {
				t.Errorf("重開後 %+v，要用別台的版本 1", it)
			}
			if err := sendQueue(t, s, q); err != nil {
				t.Fatal(err)
			}
			if c := onlyCommit(t, f); len(c.Targets) != 1 || c.Targets[0].Version == nil || *c.Targets[0].Version != 1 {
				t.Errorf("目標 %+v，要版本 1", c.Targets)
			}
			if q.Len() != 0 {
				t.Errorf("送出後佇列 %+v", q.Items())
			}
		})
	}
}

func seenOf(c rules.Change) int {
	switch c := c.(type) {
	case rules.EditTransaction:
		return c.SeenVersion
	case rules.DeleteTransaction:
		return c.SeenVersion
	}
	return -1
}

func TestKeepingTheirsRemovesTheItem(t *testing.T) {
	f, s, q, dir := conflicted(t, rules.EditTransaction{TxID: dinnerID, Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 0})
	if err := q.KeepTheirs(dinnerID); err != nil {
		t.Fatal(err)
	}
	if q.Len() != 0 || openQueue(t, dir).Len() != 0 {
		t.Errorf("佇列 %+v", q.Items())
	}
	if err := sendQueue(t, s, q); err != nil || len(f.takeCommits()) != 0 {
		t.Errorf("錯誤 %v，保留別台的版本後還送出", err)
	}
}

func TestOnlyAConflictCanBeKept(t *testing.T) {
	q := openQueue(t, t.TempDir())
	put(t, q, rules.EditTransaction{TxID: dinnerID, Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 1})
	if _, err := q.KeepMine(dinnerID); err == nil || q.KeepTheirs(dinnerID) == nil || q.Len() != 1 {
		t.Errorf("不是衝突的項目也能選，佇列 %+v", q.Items())
	}
}
