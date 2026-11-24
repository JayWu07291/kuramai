package syncer_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

const (
	commitID = "6f1c2a9e-3d4b-4c8e-a1f7-9b2e5d8c0a31"
	savedAt  = "2026-11-12T00:59:00Z"
)

func pressedSave(t *testing.T) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, savedAt)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func bankExpense() rules.Expense {
	return rules.Expense{
		Date: "2026-11-11", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard,
		Amount: 250_000, Currency: "TWD", TagIDs: []string{"trip"},
	}
}

func cashExpense(date string, amount int64) rules.Expense {
	return rules.Expense{Date: date, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: amount, Currency: "TWD"}
}

func submission(t *testing.T, e rules.Entry) syncer.Submission {
	t.Helper()
	return syncer.Submission{ID: commitID, Changes: []rules.Change{
		rules.NewTransaction{TxID: "b7c1f0a2-5d3e-4c89-9a4b-1e6f2d8c7a90", Entry: e, CreatedAt: pressedSave(t)},
	}}
}

func send(t *testing.T, s *syncer.Sync, e rules.Entry) {
	t.Helper()
	if _, err := s.Send(t.Context(), submission(t, e)); err != nil {
		t.Fatal(err)
	}
}

func onlyCommit(t *testing.T, f *fakeAPI) commitRequest {
	t.Helper()
	commits := f.takeCommits()
	if len(commits) != 1 {
		t.Fatalf("送出 %d 次，要 1 次", len(commits))
	}
	return commits[0]
}

func isUnconfirmed(err error) bool {
	var unconfirmed *syncer.UnconfirmedError
	return errors.As(err, &unconfirmed)
}

func TestANewTransactionIsSentOnTheCurrentLedgerVersion(t *testing.T) {
	f := newFakeAPI(t)
	send(t, newSync(t, f, t.TempDir()), bankExpense())
	c := onlyCommit(t, f)
	if c.CommitID != commitID || c.LedgerVersion != 8 {
		t.Errorf("送出編號 %q、帳本版本號 %d", c.CommitID, c.LedgerVersion)
	}
	if len(c.Targets) != 1 || c.Targets[0].Version != nil || len(c.Rows.Transactions) != 1 || c.Rows.Transactions[0].Item != "午餐" {
		t.Errorf("目標 %+v、交易 %+v", c.Targets, c.Rows.Transactions)
	}
}

func TestSendReturnsTheLedgerVersionThatHasTheTransaction(t *testing.T) {
	f := newFakeAPI(t)
	if got, err := newSync(t, f, t.TempDir()).Send(t.Context(), submission(t, bankExpense())); err != nil || got != 9 {
		t.Errorf("帳本版本號 %d：%v", got, err)
	}
}

func TestCachedBalancesMoveToTheNewLedgerVersion(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	if got := readAccounts(t, s).LedgerVersion; got != 8 {
		t.Errorf("讀到的餘額是版本 %d，要 8", got)
	}
	send(t, s, bankExpense())
	if acc, _ := s.CachedAccounts(); acc.LedgerVersion != 9 {
		t.Errorf("快取的餘額是版本 %d，要 9", acc.LedgerVersion)
	}
}

func TestANewTransactionIsCreatedWhenTheUserPressedSave(t *testing.T) {
	f := newFakeAPI(t)
	send(t, newSync(t, f, t.TempDir()), bankExpense())
	if got := onlyCommit(t, f).Rows.Transactions[0].CreatedAt; got != savedAt {
		t.Errorf("建立時間 %s，要 %s", got, savedAt)
	}
}

func TestTheAuditLogActorIsTheDevice(t *testing.T) {
	f := newFakeAPI(t)
	send(t, newSync(t, f, t.TempDir()), bankExpense())
	rows := onlyCommit(t, f).Rows.AuditLog
	if len(rows) == 0 || slices.ContainsFunc(rows, func(r rules.AuditRow) bool { return r.Actor != "iphone" }) {
		t.Errorf("稽核紀錄 %+v", rows)
	}
}

func countDifference(c commitRequest) (int64, bool) {
	for _, p := range c.Rows.Postings {
		if p.SubcategoryID != nil && *p.SubcategoryID == rules.UnrecordedCashID {
			return p.Amount, true
		}
	}
	return 0, false
}

func TestMissingItemsAreReadThenAssembledAgain(t *testing.T) {
	f := newFakeAPI(t)
	send(t, newSync(t, f, t.TempDir()), cashExpense("2026-11-10", 30_000))
	if paths := f.takePaths(); !slices.Contains(paths, "/api/account-transactions") {
		t.Errorf("讀取 %v，沒有照「缺少」讀現金帳戶", paths)
	}
	if got, ok := countDifference(onlyCommit(t, f)); !ok || got != 70_000 {
		t.Errorf("盤點的差額 %d，要 70000", got)
	}
}

func TestAnEditReadsItsTargetByIDThenAssemblesAgain(t *testing.T) {
	f := newFakeAPI(t)
	_, err := newSync(t, f, t.TempDir()).Send(t.Context(), syncer.Submission{ID: commitID, Changes: []rules.Change{
		rules.EditTransaction{TxID: "4b8e2d61-9c3f-4a7e-b5d1-8f2a6c0e3d97", Entry: cashExpense("2026-11-11", 200_000), SeenVersion: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if paths := f.takePaths(); !slices.Contains(paths, "/api/transactions-by-id") {
		t.Errorf("讀取 %v", paths)
	}
	if c := onlyCommit(t, f); len(c.Targets) != 1 || c.Targets[0].Version == nil || *c.Targets[0].Version != 1 {
		t.Errorf("目標 %+v", c.Targets)
	}
}

func TestASecondCommitAssemblesOnTheLedgerInMemory(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	send(t, s, cashExpense("2026-11-10", 30_000))
	f.takePaths()
	f.takeCommits()
	_, err := s.Send(t.Context(), syncer.Submission{ID: "second", Changes: []rules.Change{
		rules.NewTransaction{TxID: "second", Entry: cashExpense("2026-11-10", 20_000), CreatedAt: pressedSave(t)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if paths := f.takePaths(); !slices.Equal(paths, []string{"/api/commit"}) {
		t.Errorf("端點 %v，要只有送出", paths)
	}
	c := onlyCommit(t, f)
	if got, _ := countDifference(c); c.LedgerVersion != 9 || got != 50_000 {
		t.Errorf("帳本版本號 %d、盤點的差額 %d，要 9、50000", c.LedgerVersion, got)
	}
}

func TestAStaleLedgerIsReadAgainThenTheSameSubmissionIsSentAgain(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(f.stale(10))
	send(t, newSync(t, f, t.TempDir()), cashExpense("2026-11-10", 30_000))
	commits := f.takeCommits()
	if len(commits) != 2 {
		t.Fatalf("送出 %d 次，要 2 次", len(commits))
	}
	if commits[0].LedgerVersion != 8 || commits[1].LedgerVersion != 10 {
		t.Errorf("帳本版本號 %d、%d，要 8、10", commits[0].LedgerVersion, commits[1].LedgerVersion)
	}
	if commits[0].CommitID != commits[1].CommitID || commits[1].Rows.Transactions[0].CreatedAt != savedAt {
		t.Errorf("重送的送出編號或建立時間不同：%q、%q", commits[0].CommitID, commits[1].CommitID)
	}
	paths := f.takePaths()
	if n := len(slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return p != "/api/account-transactions" })); n != 2 {
		t.Errorf("現金帳戶讀 %d 次，要 2 次：%v", n, paths)
	}
}

func TestAReadOfANewerLedgerDuringAssemblyReadsTheLedgerAgain(t *testing.T) {
	f := newFakeAPI(t)
	changed := false
	f.onRequest(func(path string) {
		if path == "/api/account-transactions" && !changed {
			changed = true
			f.setVersion(9)
		}
	})
	send(t, newSync(t, f, t.TempDir()), cashExpense("2026-11-10", 30_000))
	if c := onlyCommit(t, f); c.LedgerVersion != 9 {
		t.Errorf("帳本版本號 %d，要 9", c.LedgerVersion)
	}
}

func TestALedgerThatKeepsChangingStopsTheSubmission(t *testing.T) {
	f := newFakeAPI(t)
	var answers []http.HandlerFunc
	for v := range 20 {
		answers = append(answers, f.stale(10+v))
	}
	f.answer(answers...)
	_, err := newSync(t, f, t.TempDir()).Send(t.Context(), submission(t, bankExpense()))
	if err == nil || isUnconfirmed(err) {
		t.Errorf("錯誤 %v", err)
	}
	if n := len(f.takeCommits()); n > 5 {
		t.Errorf("送出 %d 次", n)
	}
}

func sleepingSync(f *fakeAPI, dir string, sleep func(time.Duration)) *syncer.Sync {
	return syncer.New(syncer.Config{
		BaseURL: f.srv.URL, HTTP: http.DefaultClient, CacheDir: dir, Now: time.Now, Actor: "iphone",
		Sleep: func(_ context.Context, d time.Duration) error { sleep(d); return nil },
	})
}

func TestTemporaryFailuresAreRetriedWithBackoff(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"5xx":  status(http.StatusServiceUnavailable),
		"429":  status(http.StatusTooManyRequests),
		"網路錯誤": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeAPI(t)
			var waits []time.Duration
			f.answer(answer, answer)
			send(t, sleepingSync(f, t.TempDir(), func(d time.Duration) { waits = append(waits, d) }), bankExpense())
			if !slices.Equal(waits, []time.Duration{time.Second, 2 * time.Second}) {
				t.Errorf("等待 %v", waits)
			}
			commits := f.takeCommits()
			if len(commits) != 3 || commits[0].CommitID != commits[2].CommitID {
				t.Errorf("送出 %d 次", len(commits))
			}
		})
	}
}

func TestAFailedReadIsRetriedWithBackoff(t *testing.T) {
	f := newFakeAPI(t)
	f.breakEndpoint("/api/account-transactions")
	tries := 0
	send(t, sleepingSync(f, t.TempDir(), func(time.Duration) { tries++; f.breakEndpoint("") }), cashExpense("2026-11-10", 30_000))
	if tries != 1 {
		t.Errorf("重試 %d 次，要 1 次", tries)
	}
}

func TestASubmissionWhoseResultIsUnknownKeepsItsIDWhenSentAgain(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	down := status(http.StatusBadGateway)
	f.answer(down, down, down, down)
	if _, err := s.Send(t.Context(), submission(t, bankExpense())); !isUnconfirmed(err) {
		t.Fatalf("錯誤 %v，要 UnconfirmedError", err)
	}
	f.takeCommits()
	send(t, s, bankExpense())
	if c := onlyCommit(t, f); c.CommitID != commitID {
		t.Errorf("再送的送出編號 %q", c.CommitID)
	}
}

func TestASubmissionThatNeverLeftIsNotUnconfirmed(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	send(t, s, bankExpense())
	f.srv.Close()
	_, err := s.Send(t.Context(), submission(t, bankExpense()))
	if err == nil || isUnconfirmed(err) {
		t.Errorf("錯誤 %v", err)
	}
}

func TestASubmissionTheWorkerRecordedEarlierCountsAsSent(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	f.answer(f.stale(10), func(w http.ResponseWriter, _ *http.Request) {
		f.setVersion(9)
		f.serve(w, http.StatusOK, "commit-200.json")
		f.setVersion(10)
	})
	send(t, s, bankExpense())
	if m := cachedMonth(t, s, november); len(m.Transactions) != 1 {
		t.Errorf("版本對不上時改了快取：%+v", m.Transactions)
	}
	f.takePaths()
	readMonth(t, s, november)
	if paths := f.takePaths(); len(paths) != 5 {
		t.Errorf("版本對不上時沒有重讀整個畫面：%v", paths)
	}
}

func TestAnInputErrorIsReturnedWithoutSending(t *testing.T) {
	f := newFakeAPI(t)
	e := bankExpense()
	e.Date = "2026-02-30"
	_, err := newSync(t, f, t.TempDir()).Send(t.Context(), submission(t, e))
	var input *rules.InputError
	if !errors.As(err, &input) || input.Code != rules.CodeInvalidDate {
		t.Errorf("錯誤 %v", err)
	}
	if n := len(f.takeCommits()); n != 0 {
		t.Errorf("送出 %d 次", n)
	}
}

func TestARejectedCommitIsNotRetriedAndShowsTheWorkersMessage(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"VALIDATION_ERROR","message":"rows 有不認得的欄位"}}`))
	})
	_, err := newSync(t, f, t.TempDir()).Send(t.Context(), submission(t, bankExpense()))
	if err == nil || err.Error() != "rows 有不認得的欄位" || isUnconfirmed(err) {
		t.Errorf("錯誤 %v", err)
	}
	onlyCommit(t, f)
}

func TestARejectedLoginStopsTheSubmission(t *testing.T) {
	f := newFakeAPI(t)
	f.answer(status(http.StatusUnauthorized))
	_, err := newSync(t, f, t.TempDir()).Send(t.Context(), submission(t, bankExpense()))
	if !errors.Is(err, auth.ErrLoginRequired) {
		t.Errorf("錯誤 %v", err)
	}
	onlyCommit(t, f)
}

func cachedMonth(t *testing.T, s *syncer.Sync, month string) syncer.Month {
	t.Helper()
	m, ok := s.CachedMonth(month)
	if !ok {
		t.Fatalf("%s 不在快取中", month)
	}
	return m
}

func summaryOf(m syncer.Month, subcategory string) int64 {
	var sum int64
	for _, c := range m.Summary {
		if c.SubcategoryID != nil && *c.SubcategoryID == subcategory {
			sum += c.Amount
		}
	}
	return sum
}

func TestASentTransactionIsInTheCachedMonthWithoutReadingAgain(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	send(t, s, bankExpense())
	m := cachedMonth(t, s, november)
	if len(m.Transactions) != 2 {
		t.Fatalf("交易 %+v", m.Transactions)
	}
	if got := summaryOf(m, "lunch"); got != 430_000 {
		t.Errorf("月彙總的午餐 %d，要 430000", got)
	}
	f.takePaths()
	readMonth(t, s, november)
	if paths := f.takePaths(); !slices.Equal(paths, []string{"/api/transactions"}) {
		t.Errorf("端點 %v：其他端點的快取沒有跟上", paths)
	}
}

func TestTheCachedMonthKeepsNewestFirst(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	newer, older := bankExpense(), bankExpense()
	newer.Date, older.Date = "2026-11-12", "2026-11-01"
	_, err := s.Send(t.Context(), syncer.Submission{ID: commitID, Changes: []rules.Change{
		rules.NewTransaction{TxID: "older", Entry: older, CreatedAt: pressedSave(t)},
		rules.NewTransaction{TxID: "newer", Entry: newer, CreatedAt: pressedSave(t)},
		rules.NewTransaction{TxID: "same-day", Entry: bankExpense(), CreatedAt: pressedSave(t)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, tx := range cachedMonth(t, s, november).Transactions {
		ids = append(ids, tx.ID)
	}
	if want := []string{"newer", "same-day", "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10", "older"}; !slices.Equal(ids, want) {
		t.Errorf("順序 %v，要 %v", ids, want)
	}
}

func TestATransactionOfAnotherMonthLeavesTheCachedMonth(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	e := bankExpense()
	e.Date = "2026-10-31"
	send(t, s, e)
	if m := cachedMonth(t, s, november); len(m.Transactions) != 1 || summaryOf(m, "lunch") != 180_000 {
		t.Errorf("11 月變成 %+v", m)
	}
}

func TestAnEditReplacesTheTransactionInTheCache(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	e := cashExpense("2026-11-11", 200_000)
	_, err := s.Send(t.Context(), syncer.Submission{ID: commitID, Changes: []rules.Change{
		rules.EditTransaction{TxID: "4b8e2d61-9c3f-4a7e-b5d1-8f2a6c0e3d97", Entry: e, SeenVersion: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := summaryOf(cachedMonth(t, s, november), "lunch"); got != 200_000 {
		t.Errorf("月彙總的午餐 %d，要 180000 - 180000 + 200000 = 200000", got)
	}
}

func balancesOf(t *testing.T, s *syncer.Sync) map[string]syncer.AccountBalance {
	t.Helper()
	acc, ok := s.CachedAccounts()
	if !ok {
		t.Fatal("帳戶不在快取中")
	}
	out := map[string]syncer.AccountBalance{}
	for _, b := range acc.Balances {
		out[b.PaymentAccountID] = b
	}
	return out
}

func TestASentTransactionMovesTheCachedBalances(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readAccounts(t, s)
	send(t, s, bankExpense())
	got := balancesOf(t, s)
	if got["esun"].Amount != -14_750_000 || got["cash"].Amount != 0 {
		t.Errorf("餘額 %+v", got)
	}
	if jpy := got["cash-jpy"]; jpy.Amount != 14_210_000 || jpy.OrigAmount == nil || *jpy.OrigAmount != 49_000_000 {
		t.Errorf("外幣帳戶的餘額 %+v", jpy)
	}
}

func TestATransferMovesBothCachedBalances(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readAccounts(t, s)
	send(t, s, rules.Transfer{Date: "2026-11-12", FromAccountID: "esun", ToAccountID: "cash", Amount: 500_000})
	if got := balancesOf(t, s); got["esun"].Amount != -15_000_000 || got["cash"].Amount != 500_000 {
		t.Errorf("餘額 %+v", got)
	}
}

func TestABalanceThatWasNotReadIsNotGuessed(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readAccounts(t, s)
	send(t, s, rules.Transfer{Date: "2026-11-12", FromAccountID: "esun", ToAccountID: "taishin", Amount: 500})
	if got, ok := balancesOf(t, s)["taishin"]; ok {
		t.Errorf("台新的餘額 %+v", got)
	}
}

func TestItemsStillMissingAfterThreeReadsStopTheSubmission(t *testing.T) {
	f := newFakeAPI(t)
	_, err := newSync(t, f, t.TempDir()).Send(t.Context(), syncer.Submission{ID: commitID, Changes: []rules.Change{
		rules.DeleteTransaction{TxID: "no-such-transaction", SeenVersion: 1},
	}})
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		t.Errorf("錯誤 %v，要 MissingError", err)
	}
	paths := f.takePaths()
	if n := len(slices.DeleteFunc(paths, func(p string) bool { return p != "/api/transactions-by-id" })); n != 3 {
		t.Errorf("依 id 讀 %d 次，要 3 次", n)
	}
}

func TestACascadedCashCountChangesTheCachedSummaryByItsDifference(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	send(t, s, cashExpense("2026-11-10", 30_000))
	if got := summaryOf(cachedMonth(t, s, november), rules.UnrecordedCashID); got != -30_000 {
		t.Errorf("未記錄的現金支出變動 %d，要 -30000", got)
	}
}

func TestASentTransactionUpdatesItsMerchantInTheCache(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	if _, err := s.ReadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := bankExpense()
	e.MerchantID, e.Item = "dintaifung", "小籠包"
	send(t, s, e)
	settings, ok := s.CachedSettings()
	if !ok || len(settings.Merchants) != 1 || settings.Merchants[0].Last.Item != "小籠包" {
		t.Errorf("店家 %+v", settings.Merchants)
	}
}

func TestAStaleCacheIsNotUpdatedByACommit(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	f.setVersion(9)
	send(t, s, bankExpense())
	if m := cachedMonth(t, s, november); len(m.Transactions) != 1 {
		t.Errorf("舊版本的快取被改成 %+v", m.Transactions)
	}
	f.takePaths()
	readMonth(t, s, november)
	if paths := f.takePaths(); !slices.Contains(paths, "/api/monthly-summary") {
		t.Errorf("過期的月彙總沒有重讀：%v", paths)
	}
}

func TestACommitThatEndsAfterClearingTheCacheLeavesNoCache(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	f.answer(func(w http.ResponseWriter, r *http.Request) {
		if err := s.ClearCache(); err != nil {
			t.Error(err)
		}
		f.accept(w, r)
	})
	send(t, s, bankExpense())
	if _, ok := s.CachedMonth(november); ok {
		t.Error("清除後又有快取")
	}
}

func TestExpiringTheCacheReadsTheLedgerAgainBeforeSending(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	send(t, s, bankExpense())
	s.ExpireCache()
	f.takePaths()
	send(t, s, bankExpense())
	if paths := f.takePaths(); !slices.Contains(paths, "/api/payment-accounts") {
		t.Errorf("端點 %v：沒有重讀帳本", paths)
	}
}

func TestSettingsReadOnceComeFromTheCacheOffline(t *testing.T) {
	f, dir := newFakeAPI(t), t.TempDir()
	if _, err := newSync(t, f, dir).ReadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()
	s, ok := newSync(t, f, dir).CachedSettings()
	if !ok || len(s.PaymentAccounts) != 3 || len(s.Subcategories) == 0 || len(s.Merchants) != 1 || len(s.Tags) != 2 {
		t.Errorf("設定 %+v", s)
	}
}

func TestNewIDsAreRandomUUIDs(t *testing.T) {
	a, b := syncer.NewID(), syncer.NewID()
	if a == b || len(a) != 36 || a[14] != '4' {
		t.Errorf("id %q、%q", a, b)
	}
}
