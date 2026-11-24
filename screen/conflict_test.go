package screen_test

import (
	"fmt"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func conflictWith(t *testing.T, a *screen.App, s *syncer.Sync, sub syncer.Submission, theirs rules.StoredTransaction) {
	t.Helper()
	entrySent(a, s, sub, 0, &rules.ConflictError{TxID: theirs.ID, Seen: 1, Current: theirs.Version, Theirs: theirs})
}

func editConflict(t *testing.T) *screen.App {
	t.Helper()
	a, s := editing(t, stored(t, "tx", 1, expense(nil)))
	press(a.Entry, "AC", "2", "0", "0")
	conflictWith(t, a, s, save(t, a), stored(t, "tx", 2, expense(func(e *rules.Expense) { e.Amount, e.Note = 300, "車站" })))
	return a
}

func field(t *testing.T, c screen.Conflict, label string) screen.ConflictField {
	t.Helper()
	for _, f := range c.Fields {
		if f.Label == label {
			return f
		}
	}
	t.Fatalf("衝突沒有「%s」：%+v", label, c.Fields)
	return screen.ConflictField{}
}

func TestAConflictShowsBothVersions(t *testing.T) {
	c, ok := editConflict(t).Conflict()
	if !ok {
		t.Fatal("沒有衝突要選")
	}
	if f := field(t, c, "金額"); f.Mine != "TWD 200" || f.Theirs != "TWD 300" {
		t.Errorf("金額 %+v，要這台 200、別台 300", f)
	}
	if f := field(t, c, "子類別"); f.Mine != "午餐" || f.Theirs != "午餐" {
		t.Errorf("子類別 %+v", f)
	}
	if c.MineNote != "" || c.TheirsNote != "" || c.Title != "拉麵 TWD 200" {
		t.Errorf("衝突 %+v", c)
	}
}

func TestOnlyTheFieldsThatDifferAreMarked(t *testing.T) {
	c, _ := editConflict(t).Conflict()
	var marked []string
	for _, f := range c.Fields {
		if f.Differs {
			marked = append(marked, f.Label)
		}
	}
	if fmt.Sprint(marked) != "[金額 備註]" {
		t.Errorf("標記 %v，要金額和備註", marked)
	}
}

func TestAConflictOfADeleteIsDeletingTheTransaction(t *testing.T) {
	a, s := editing(t, stored(t, "tx", 1, expense(nil)))
	a.Entry.AskingDelete = true
	sub, ok := a.EntryDelete()
	if !ok {
		t.Fatal(a.Entry.Error)
	}
	conflictWith(t, a, s, sub, stored(t, "tx", 2, expense(func(e *rules.Expense) { e.Amount = 300 })))
	c, _ := a.Conflict()
	if c.MineNote != "刪除這筆交易" || field(t, c, "金額").Theirs != "TWD 300" {
		t.Errorf("衝突 %+v", c)
	}
	for _, f := range c.Fields {
		if f.Mine != "" || f.Differs {
			t.Errorf("這台是刪除，欄位 %+v", f)
		}
	}
}

func TestAConflictWithATransactionDeletedOnAnotherDeviceSaysSo(t *testing.T) {
	a, s := editing(t, stored(t, "tx", 1, expense(nil)))
	theirs := stored(t, "tx", 2, expense(nil))
	deletedAt := "2026-11-12T08:00:00Z"
	theirs.DeletedAt = &deletedAt
	conflictWith(t, a, s, save(t, a), theirs)
	c, _ := a.Conflict()
	if c.TheirsNote != "別台已刪除這筆交易" || field(t, c, "金額").Theirs != "" {
		t.Errorf("衝突 %+v", c)
	}
}

func threeConflicts(t *testing.T) (*screen.App, *syncer.Queue) {
	t.Helper()
	s := newSync(t, "http://127.0.0.1:1")
	a := newApp(screen.Preferences{})
	q := openQueue(t, t.TempDir())
	a.UseQueue(q)
	var txs []rules.StoredTransaction
	for i := range 3 {
		txs = append(txs, stored(t, fmt.Sprint("tx", i), 1, expense(func(e *rules.Expense) { e.Item = fmt.Sprint("拉麵", i) })))
	}
	for _, tx := range txs {
		a.HomeRead("2026-11", syncer.Month{Transactions: txs, Settings: entrySettings()}, nil)
		showCached(a, s)
		a.OpenTransaction(tx.ID)
		a.EntrySettingsRead(entrySettings(), nil)
		press(a.Entry, "AC", "2", "0", "0")
		theirs := tx
		theirs.Version = 2
		conflictWith(t, a, s, save(t, a), theirs)
	}
	return a, q
}

func TestThreeConflictsLeaveTwoMoreToChoose(t *testing.T) {
	a, _ := threeConflicts(t)
	if c, _ := a.Conflict(); c.Remaining != "還有 2 筆要選" {
		t.Errorf("%q，要「還有 2 筆要選」", c.Remaining)
	}
	a.KeepTheirs()
	if c, _ := a.Conflict(); c.Remaining != "還有 1 筆要選" {
		t.Errorf("選了 1 筆後 %q", c.Remaining)
	}
	a.KeepTheirs()
	if c, ok := a.Conflict(); !ok || c.Remaining != "" {
		t.Errorf("最後 1 筆 %q", c.Remaining)
	}
}

func TestKeepingMineSendsItOnTheirVersion(t *testing.T) {
	a, q := threeConflicts(t)
	sub, ok := a.KeepMine()
	got, edit := sub.Changes[0].(rules.EditTransaction)
	if !ok || !edit || got.TxID != "tx0" || got.SeenVersion != 2 {
		t.Fatalf("送出 %+v", sub)
	}
	if it, _ := q.Item("tx0"); it.Conflict || it.SubmissionID != sub.ID {
		t.Errorf("佇列 %+v", it)
	}
	if n := len(a.Failed()); n != 2 || a.Unsent() != 3 {
		t.Errorf("還有 %d 筆衝突、%d 筆沒送出", n, a.Unsent())
	}
}

func TestKeepingTheirsDropsTheChange(t *testing.T) {
	a, q := threeConflicts(t)
	a.KeepTheirs()
	if _, ok := q.Item("tx0"); ok || a.Unsent() != 2 {
		t.Errorf("佇列 %+v、%d 筆沒送出", q.Items(), a.Unsent())
	}
}

func TestAFailureThatIsNotAConflictIsNotChosen(t *testing.T) {
	a, _ := failedEntry(t, &rules.InputError{Message: "付款帳戶已封存"})
	if _, ok := a.Conflict(); ok {
		t.Error("送出失敗不是衝突")
	}
}

func TestKeepingMineOfATransactionDeletedOnAnotherDeviceAddsItAgain(t *testing.T) {
	a, s := editing(t, stored(t, "tx", 1, expense(nil)))
	theirs := stored(t, "tx", 2, expense(nil))
	deletedAt := "2026-11-12T08:00:00Z"
	theirs.DeletedAt = &deletedAt
	conflictWith(t, a, s, save(t, a), theirs)
	sub, _ := a.KeepMine()
	if added, ok := sub.Changes[0].(rules.NewTransaction); !ok || added.TxID == "tx" {
		t.Errorf("送出 %+v，要用新的 id 新增", sub)
	}
	if _, ok := a.Conflict(); ok || a.Unsent() != 1 {
		t.Errorf("還有衝突，或沒送出的 %d 筆", a.Unsent())
	}
}

func TestATransactionAddedAgainAfterAConflictIsEditedAsANewOne(t *testing.T) {
	a, s := editing(t, stored(t, "tx", 1, expense(nil)))
	theirs := stored(t, "tx", 2, expense(nil))
	deletedAt := "2026-11-12T08:00:00Z"
	theirs.DeletedAt = &deletedAt
	conflictWith(t, a, s, save(t, a), theirs)
	sub, _ := a.KeepMine()
	entrySent(a, s, sub, 0, &rules.InputError{Message: "付款帳戶已封存"})
	a.EditFailed(a.Failed()[0])
	a.EntrySettingsRead(entrySettings(), nil)
	again := save(t, a)
	if _, ok := again.Changes[0].(rules.NewTransaction); !ok || a.Unsent() != 1 {
		t.Errorf("再改後送出 %+v、%d 筆沒送出，要只有 1 筆新增", again.Changes[0], a.Unsent())
	}
}
