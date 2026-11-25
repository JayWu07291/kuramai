package screen_test

import (
	"net/http/httptest"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func openQueue(t *testing.T, dir string) *syncer.Queue {
	t.Helper()
	q, err := syncer.OpenQueue(dir)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func queuedHome(t *testing.T, dir string) (*screen.App, *syncer.Sync, *syncer.Queue) {
	t.Helper()
	a, s := homeWithEntry(t)
	q := openQueue(t, dir)
	a.UseQueue(q)
	return a, s, q
}

func savedOffline(t *testing.T) (*screen.App, *syncer.Sync, *syncer.Queue) {
	t.Helper()
	a, s, q := queuedHome(t, t.TempDir())
	a.CameOnline(false)
	save(t, a)
	return a, s, q
}

func sendQueue(t *testing.T, a *screen.App, s *syncer.Sync, q *syncer.Queue) {
	t.Helper()
	a.SendQueued()
	err := s.SendQueue(t.Context(), q, func(sub syncer.Submission, version int, err error) { entrySent(a, s, sub, version, err) })
	if err != nil {
		t.Fatal(err)
	}
}

func neverSent(t *testing.T) error {
	t.Helper()
	srv := httptest.NewServer(nil)
	srv.Close()
	_, err := newSync(t, srv.URL).Send(t.Context(), syncer.Submission{ID: "x", Changes: []rules.Change{rules.DeleteTransaction{TxID: "x", SeenVersion: 1}}})
	if !syncer.IsTemporary(err) {
		t.Fatalf("錯誤 %v，要網路錯誤", err)
	}
	return err
}

func TestATransactionSavedOfflineIsQueuedAtOnce(t *testing.T) {
	a, _, q := savedOffline(t)
	if r := row(t, a, "晚餐"); !r.Queued || r.Amount.Text != "$-80" {
		t.Errorf("列 %+v，要排隊中、-80", r)
	}
	if len(a.Failed()) != 0 || q.Len() != 1 {
		t.Errorf("送出失敗 %d 筆、佇列 %d 項", len(a.Failed()), q.Len())
	}
}

func TestTheMonthTotalsLeaveOutQueuedTransactions(t *testing.T) {
	a, s, _ := queuedHome(t, t.TempDir())
	before := a.Home.Content
	a.CameOnline(false)
	save(t, a)
	showCached(a, s)
	h := a.Home.Content
	if h.Expense != before.Expense || h.Balance != before.Balance || h.QueuedNote != "另有 1 筆排隊中" {
		t.Errorf("支出 %v、結餘 %v、%q；排入前 %v、%v", h.Expense, h.Balance, h.QueuedNote, before.Expense, before.Balance)
	}
	for _, d := range h.Days {
		if d.Date == today && d.Total != nil {
			t.Errorf("今天的小計 %v，只有排隊中的交易", d.Total)
		}
	}
}

func TestTheAccountBalancesLeaveOutQueuedTransactions(t *testing.T) {
	a, _, _ := queuedHome(t, t.TempDir())
	before := account(t, a, "esun").Balance
	a.CameOnline(false)
	save(t, a)
	if got := account(t, a, "esun").Balance; got != before || a.Accounts.Content.QueuedNote != "另有 1 筆排隊中" {
		t.Errorf("玉山 %s、%q；排入前 %s", got, a.Accounts.Content.QueuedNote, before)
	}
}

func TestAQueuedForeignTransactionIsCalculatedOnline(t *testing.T) {
	a, _, _ := queuedHome(t, t.TempDir())
	a.CameOnline(false)
	a.Entry.ChooseAccount("cash-jpy")
	press(a.Entry, "AC", "1", "0", "0", "0")
	save(t, a)
	if r := row(t, a, "晚餐"); !r.Queued || r.Amount.Text != "¥-1,000" || r.HomeNote != "上線後計算" {
		t.Errorf("列 %+v", r)
	}
}

func TestAQueuedTransactionIsSentWhenOnline(t *testing.T) {
	a, s, q := savedOffline(t)
	a.CameOnline(true)
	sendQueue(t, a, s, q)
	if r := row(t, a, "晚餐"); r.Queued || q.Len() != 0 || a.Home.Content.QueuedNote != "" {
		t.Errorf("列 %+v、佇列 %d 項、%q", r, q.Len(), a.Home.Content.QueuedNote)
	}
}

func TestANetworkErrorLeavesTheTransactionQueued(t *testing.T) {
	a, s, q := queuedHome(t, t.TempDir())
	entrySent(a, s, save(t, a), 0, neverSent(t))
	if r := row(t, a, "晚餐"); !r.Queued || len(a.Failed()) != 0 || q.Len() != 1 {
		t.Errorf("列 %+v、送出失敗 %d 筆、佇列 %d 項", r, len(a.Failed()), q.Len())
	}
}

func TestARejectedTransactionIsSentAgainAfterRetry(t *testing.T) {
	a, s, q := queuedHome(t, t.TempDir())
	entrySent(a, s, save(t, a), 0, &rules.InputError{Message: "子類別已封存"})
	if f := a.Failed(); len(f) != 1 || f[0].Error != "子類別已封存" {
		t.Fatalf("送出失敗 %+v", f)
	}
	a.SendAgain(a.Failed()[0])
	if items := q.Items(); len(items) != 1 || items[0].Failed != "" {
		t.Errorf("重試後佇列 %+v", items)
	}
	sendQueue(t, a, s, q)
	if q.Len() != 0 || a.Unsent() != 0 {
		t.Errorf("佇列 %d 項、沒有送出 %d 筆", q.Len(), a.Unsent())
	}
}

func TestADroppedTransactionLeavesTheQueue(t *testing.T) {
	a, s, q := queuedHome(t, t.TempDir())
	entrySent(a, s, save(t, a), 0, &rules.InputError{Message: "子類別已封存"})
	a.DropFailed(a.Failed()[0])
	if q.Len() != 0 || a.Unsent() != 0 || hasRow(a, "晚餐") {
		t.Errorf("佇列 %d 項、沒有送出 %d 筆", q.Len(), a.Unsent())
	}
}

func TestAQueuedTransactionEditedOfflineStaysOneNewItem(t *testing.T) {
	a, s, q := savedOffline(t)
	a.OpenTransaction(row(t, a, "晚餐").TxID)
	a.EntrySettingsCached(s.CachedSettings())
	press(a.Entry, "AC", "9", "5")
	save(t, a)
	items := q.Items()
	if len(items) != 1 || a.Unsent() != 1 {
		t.Fatalf("佇列 %+v、沒有送出 %d 筆", items, a.Unsent())
	}
	if _, ok := items[0].Change.(rules.NewTransaction); !ok || row(t, a, "晚餐").Amount.Text != "$-95" {
		t.Errorf("佇列 %+v、列 %+v", items, row(t, a, "晚餐"))
	}
}

func TestAQueuedTransactionDeletedOfflineLeavesTheQueue(t *testing.T) {
	a, s, q := savedOffline(t)
	a.OpenTransaction(row(t, a, "晚餐").TxID)
	a.EntrySettingsCached(s.CachedSettings())
	if _, ok := a.EntryDelete(); ok {
		t.Error("要送出不存在的交易的刪除")
	}
	if q.Len() != 0 || a.Unsent() != 0 || hasRow(a, "晚餐") || a.Entry != nil {
		t.Errorf("佇列 %d 項、沒有送出 %d 筆、表單 %v", q.Len(), a.Unsent(), a.Entry)
	}
}

func TestAReopenedAppShowsTheQueuedTransactions(t *testing.T) {
	dir := t.TempDir()
	a, s, _ := queuedHome(t, dir)
	a.CameOnline(false)
	save(t, a)
	reopened := screen.New(true, false, today, screen.Preferences{})
	reopened.UseQueue(openQueue(t, dir))
	showCached(&reopened, s)
	if r := row(t, &reopened, "晚餐"); !r.Queued || reopened.Unsent() != 1 {
		t.Errorf("列 %+v、沒有送出 %d 筆", r, reopened.Unsent())
	}
}

func TestLoggingOutWithQueuedTransactionsAsksFirst(t *testing.T) {
	a, _, q := savedOffline(t)
	if a.AskLogout() || a.LogoutWarning != "還有 1 筆排隊中的交易沒送出" {
		t.Fatalf("登出 %q", a.LogoutWarning)
	}
	a.CancelLogout()
	if a.LogoutWarning != "" || q.Len() != 1 {
		t.Errorf("取消登出後 %q、佇列 %d 項", a.LogoutWarning, q.Len())
	}
}

func TestLoggingOutCanDropTheQueuedTransactions(t *testing.T) {
	a, _, q := savedOffline(t)
	a.AskLogout()
	if !a.DropQueueAndLogout() || q.Len() != 0 || a.Unsent() != 0 || a.LogoutWarning != "" {
		t.Errorf("佇列 %d 項、沒有送出 %d 筆、%q", q.Len(), a.Unsent(), a.LogoutWarning)
	}
}

func TestLoggingOutWithAnEmptyQueueAsksNothing(t *testing.T) {
	a, _, _ := queuedHome(t, t.TempDir())
	if !a.AskLogout() || a.LogoutWarning != "" {
		t.Errorf("登出 %q", a.LogoutWarning)
	}
}

func TestOfflineCategoriesAndMerchantsCannotBeChanged(t *testing.T) {
	a, _ := entryWithCategories(t)
	a.CameOnline(false)
	a.OpenCategoryForm("", rules.KindExpense)
	a.CategoryForm.Name = "寵物"
	if _, ok := a.CategorySave(); ok || a.CategoryForm.Change.Error == "" {
		t.Error("離線時送出了主類別")
	}
	a.OpenMerchantForm("")
	a.MerchantForm.Name = "早餐店"
	if _, ok := a.MerchantSave(); ok || a.MerchantForm.Change.Error == "" {
		t.Error("離線時送出了店家")
	}
}

func TestTheAppKnowsWhenItIsOffline(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.CameOnline(false)
	if a.Online() {
		t.Error("離線時說有連線")
	}
	a.CameOnline(true)
	if !a.Online() {
		t.Error("連線恢復後說離線")
	}
}
