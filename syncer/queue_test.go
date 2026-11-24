package syncer_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

const (
	txA = "b7c1f0a2-5d3e-4c89-9a4b-1e6f2d8c7a90"
	txB = "c2d4e6f8-1a3b-4c5d-8e9f-0a1b2c3d4e5f"
)

func openQueue(t *testing.T, dir string) *syncer.Queue {
	t.Helper()
	q, err := syncer.OpenQueue(dir)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func put(t *testing.T, q *syncer.Queue, c rules.Change) syncer.Submission {
	t.Helper()
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{c}}
	if err := q.Put(sub); err != nil {
		t.Fatal(err)
	}
	return sub
}

func newTx(t *testing.T, id string, e rules.Entry) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, Entry: e, CreatedAt: pressedSave(t)}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAReopenedQueueHasTheSameItems(t *testing.T) {
	dir := t.TempDir()
	q := openQueue(t, dir)
	put(t, q, newTx(t, txA, bankExpense()))
	put(t, q, rules.EditTransaction{TxID: txB, Entry: cashExpense("2026-11-10", 30_000), SeenVersion: 4})
	put(t, q, rules.DeleteTransaction{TxID: "d1", SeenVersion: 7})
	if got, want := asJSON(t, openQueue(t, dir).Items()), asJSON(t, q.Items()); got != want {
		t.Errorf("重開後 %s\n要 %s", got, want)
	}
	if n := len(q.Items()); n != 3 {
		t.Errorf("佇列有 %d 項，要 3 項", n)
	}
}

func TestANewTransactionEditedInTheQueueIsStillANew(t *testing.T) {
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, bankExpense()))
	put(t, q, newTx(t, txB, bankExpense()))
	edited := put(t, q, rules.EditTransaction{TxID: txA, Entry: cashExpense("2026-11-10", 30_000), SeenVersion: 1})
	items := q.Items()
	got, ok := items[0].Change.(rules.NewTransaction)
	if len(items) != 2 || !ok || got.TxID != txA || !got.CreatedAt.Equal(pressedSave(t)) {
		t.Fatalf("佇列 %+v", items)
	}
	if asJSON(t, got.Entry) != asJSON(t, cashExpense("2026-11-10", 30_000)) || items[0].SubmissionID != edited.ID {
		t.Errorf("內容 %+v、送出編號 %s", got.Entry, items[0].SubmissionID)
	}
}

func TestANewTransactionDeletedInTheQueueLeavesTheQueue(t *testing.T) {
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, bankExpense()))
	put(t, q, rules.DeleteTransaction{TxID: txA, SeenVersion: 1})
	if n := q.Len(); n != 0 {
		t.Errorf("佇列有 %d 項", n)
	}
}

func TestAnEditDeletedInTheQueueBecomesADeleteOfTheVersionFirstSeen(t *testing.T) {
	q := openQueue(t, t.TempDir())
	put(t, q, rules.EditTransaction{TxID: txA, Entry: bankExpense(), SeenVersion: 4})
	put(t, q, rules.DeleteTransaction{TxID: txA, SeenVersion: 1})
	items := q.Items()
	if len(items) != 1 || asJSON(t, items[0].Change) != asJSON(t, rules.DeleteTransaction{TxID: txA, SeenVersion: 4}) {
		t.Errorf("佇列 %+v", items)
	}
}

func TestAQueueFileOfVersion1StillReads(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile("testdata/queue-v1.json")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "queue.json"), data, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	written := bankExpense()
	written.Amount = 250
	want := []syncer.Item{
		{SubmissionID: commitID, Change: newTx(t, txA, written)},
		{SubmissionID: "s2", Change: rules.EditTransaction{TxID: txB, Entry: cashExpense("2026-11-10", 30), SeenVersion: 4}},
		{SubmissionID: "s3", Change: rules.DeleteTransaction{TxID: "d1", SeenVersion: 7}},
	}
	if got := openQueue(t, dir).Items(); asJSON(t, got) != asJSON(t, want) {
		t.Errorf("讀到 %s\n要 %s", asJSON(t, got), asJSON(t, want))
	}
}

func TestAQueueFileOfAnUnknownVersionIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "queue.json")
	newer := []byte(`{"version":99,"items":[]}`)
	if err := os.WriteFile(path, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := syncer.OpenQueue(dir); err == nil {
		t.Error("讀了不認得的版本")
	}
	if data, _ := os.ReadFile(path); string(data) != string(newer) {
		t.Errorf("檔案變成 %s", data)
	}
}

func sendQueue(t *testing.T, s *syncer.Sync, q *syncer.Queue) error {
	t.Helper()
	return s.SendQueue(t.Context(), q, func(syncer.Submission, int, error) {})
}

func commitIDs(commits []commitRequest) []string {
	var ids []string
	for _, c := range commits {
		ids = append(ids, c.CommitID)
	}
	return ids
}

func TestQueuedItemsAreSentInTheOrderTheyWereQueued(t *testing.T) {
	f := newFakeAPI(t)
	q := openQueue(t, t.TempDir())
	first := put(t, q, newTx(t, txA, bankExpense()))
	second := put(t, q, newTx(t, txB, cashExpense("2026-11-10", 30_000)))
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	if got := commitIDs(f.takeCommits()); !slices.Equal(got, []string{first.ID, second.ID}) {
		t.Errorf("送出 %v，要 %v", got, []string{first.ID, second.ID})
	}
	if n := q.Len(); n != 0 {
		t.Errorf("送出後佇列還有 %d 項", n)
	}
}

func TestATemporaryFailureKeepsTheItemAndTheItemsAfterIt(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"5xx":  status(http.StatusServiceUnavailable),
		"429":  status(http.StatusTooManyRequests),
		"網路錯誤": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeAPI(t)
			f.answer(answer, answer, answer, answer)
			q := openQueue(t, t.TempDir())
			first := put(t, q, newTx(t, txA, bankExpense()))
			put(t, q, newTx(t, txB, cashExpense("2026-11-10", 30_000)))
			if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err == nil {
				t.Error("沒有回報錯誤")
			}
			items := q.Items()
			if len(items) != 2 || items[0].Failed != "" || items[1].Failed != "" {
				t.Errorf("佇列 %+v", items)
			}
			for _, id := range commitIDs(f.takeCommits()) {
				if id != first.ID {
					t.Errorf("送了後面的 %s", id)
				}
			}
		})
	}
}

func TestARejectedItemIsMarkedFailedAndTheNextItemIsSent(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"VALIDATION_ERROR","message":"rows 有不認得的欄位"}}`))
	})
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, bankExpense()))
	second := put(t, q, newTx(t, txB, cashExpense("2026-11-10", 30_000)))
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	items := q.Items()
	if len(items) != 1 || items[0].TxID() != txA || items[0].Failed != "rows 有不認得的欄位" {
		t.Errorf("佇列 %+v", items)
	}
	if got := commitIDs(f.takeCommits()); len(got) != 2 || got[1] != second.ID {
		t.Errorf("送出 %v", got)
	}
}

func TestAnInputErrorMarksTheItemFailed(t *testing.T) {
	f := newFakeAPI(t)
	e := bankExpense()
	e.Date = "2026-02-30"
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, e))
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	if items := q.Items(); len(items) != 1 || items[0].Failed == "" {
		t.Errorf("佇列 %+v", items)
	}
}

func TestAFailedItemIsSentAgainOnlyAfterARetry(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(status(http.StatusBadRequest))
	s := newSync(t, f, t.TempDir())
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, bankExpense()))
	_ = sendQueue(t, s, q)
	f.takeCommits()
	_ = sendQueue(t, s, q)
	if n := len(f.takeCommits()); n != 0 {
		t.Errorf("沒有重試就送了 %d 次", n)
	}
	q.Retry(txA)
	if err := sendQueue(t, s, q); err != nil || q.Len() != 0 {
		t.Errorf("重試後 %v，佇列 %d 項", err, q.Len())
	}
}

func TestAnItemSentAgainAfterAStaleLedgerKeepsItsSubmissionID(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(f.stale(9))
	q := openQueue(t, t.TempDir())
	sub := put(t, q, newTx(t, txA, bankExpense()))
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	if got := commitIDs(f.takeCommits()); !slices.Equal(got, []string{sub.ID, sub.ID}) {
		t.Errorf("送出 %v，要 2 次 %s", got, sub.ID)
	}
}

func TestAnEditEditedInTheQueueKeepsTheVersionFirstSeen(t *testing.T) {
	q := openQueue(t, t.TempDir())
	put(t, q, rules.EditTransaction{TxID: txA, Entry: bankExpense(), SeenVersion: 4})
	put(t, q, rules.EditTransaction{TxID: txA, Entry: cashExpense("2026-11-10", 30_000), SeenVersion: 1})
	want := rules.EditTransaction{TxID: txA, Entry: cashExpense("2026-11-10", 30_000), SeenVersion: 4}
	if items := q.Items(); len(items) != 1 || asJSON(t, items[0].Change) != asJSON(t, want) {
		t.Errorf("佇列 %+v", items)
	}
}

func TestAnEditOfAConflictedItemTakesTheVersionSeenNow(t *testing.T) {
	q := openQueue(t, t.TempDir())
	sub := put(t, q, rules.EditTransaction{TxID: txA, Entry: bankExpense(), SeenVersion: 3})
	if err := q.Sent(sub.ID, &rules.ConflictError{}); err != nil {
		t.Fatal(err)
	}
	put(t, q, rules.EditTransaction{TxID: txA, Entry: cashExpense("2026-11-10", 30_000), SeenVersion: 5})
	items := q.Items()
	if got, ok := items[0].Change.(rules.EditTransaction); len(items) != 1 || !ok || got.SeenVersion != 5 || items[0].Conflict {
		t.Errorf("佇列 %+v", items)
	}
}

func TestADeleteOfAConflictedItemTakesTheVersionSeenNow(t *testing.T) {
	q := openQueue(t, t.TempDir())
	sub := put(t, q, rules.EditTransaction{TxID: txA, Entry: bankExpense(), SeenVersion: 3})
	if err := q.Sent(sub.ID, &rules.ConflictError{}); err != nil {
		t.Fatal(err)
	}
	put(t, q, rules.DeleteTransaction{TxID: txA, SeenVersion: 5})
	if items := q.Items(); len(items) != 1 || asJSON(t, items[0].Change) != asJSON(t, rules.DeleteTransaction{TxID: txA, SeenVersion: 5}) {
		t.Errorf("佇列 %+v", items)
	}
}

func TestAQueuedDeleteTakesNoOtherChange(t *testing.T) {
	q := openQueue(t, t.TempDir())
	put(t, q, rules.DeleteTransaction{TxID: txA, SeenVersion: 4})
	err := q.Put(syncer.Submission{ID: "s", Changes: []rules.Change{rules.EditTransaction{TxID: txA, Entry: bankExpense(), SeenVersion: 4}}})
	if _, ok := q.Items()[0].Change.(rules.DeleteTransaction); err == nil || !ok {
		t.Errorf("錯誤 %v、佇列 %+v", err, q.Items())
	}
}

func TestAnItemBeingSentTakesNoChange(t *testing.T) {
	f := newFakeAPI(t)
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, bankExpense()))
	var during error
	f.onRequest(func(path string) {
		if path == "/api/payment-accounts" && during == nil {
			during = q.Put(syncer.Submission{ID: "s", Changes: []rules.Change{rules.DeleteTransaction{TxID: txA, SeenVersion: 1}}})
		}
	})
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err != nil {
		t.Fatal(err)
	}
	if during == nil || q.Len() != 0 {
		t.Errorf("送出中合併的錯誤 %v、佇列 %d 項", during, q.Len())
	}
}

func TestARejectedLoginKeepsTheItemAndStops(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(status(http.StatusUnauthorized))
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, bankExpense()))
	put(t, q, newTx(t, txB, cashExpense("2026-11-10", 30_000)))
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); err == nil {
		t.Error("沒有回報錯誤")
	}
	if items := q.Items(); len(items) != 2 || items[0].Failed != "" || len(f.takeCommits()) != 1 {
		t.Errorf("佇列 %+v", items)
	}
}

func TestUpdateRequiredKeepsTheQueueAndStops(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(updateRequired)
	q := openQueue(t, t.TempDir())
	put(t, q, newTx(t, txA, bankExpense()))
	put(t, q, newTx(t, txB, cashExpense("2026-11-10", 30_000)))
	before := asJSON(t, q.Items())
	if err := sendQueue(t, newSync(t, f, t.TempDir()), q); !syncer.IsUpdateRequired(err) {
		t.Errorf("錯誤 %v，要需要更新", err)
	}
	if got := asJSON(t, q.Items()); got != before {
		t.Errorf("佇列 %s，要 %s", got, before)
	}
	if n := len(f.takeCommits()); n != 1 {
		t.Errorf("送出 %d 次，要 1 次", n)
	}
}

func TestAQueueKeptForAnUpdateIsSentAfterTheUpdate(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(updateRequired)
	dir := t.TempDir()
	q := openQueue(t, dir)
	put(t, q, newTx(t, txA, bankExpense()))
	_ = sendQueue(t, newSync(t, f, t.TempDir()), q)
	updated := openQueue(t, dir)
	if err := sendQueue(t, newSync(t, f, t.TempDir()), updated); err != nil {
		t.Fatal(err)
	}
	if items := updated.Items(); len(items) != 0 {
		t.Errorf("更新後還排著 %+v", items)
	}
}
