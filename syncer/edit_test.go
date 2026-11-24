package syncer_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

const dinnerID = "4b8e2d61-9c3f-4a7e-b5d1-8f2a6c0e3d97"

func onlyTransaction(t *testing.T, m syncer.Month) rules.StoredTransaction {
	t.Helper()
	if len(m.Transactions) != 1 {
		t.Fatalf("交易 %d 筆，要 1 筆", len(m.Transactions))
	}
	return m.Transactions[0]
}

func editOf(tx rules.StoredTransaction, e rules.Entry) syncer.Submission {
	return syncer.Submission{ID: commitID, Changes: []rules.Change{rules.EditTransaction{TxID: tx.ID, Entry: e, SeenVersion: tx.Version}}}
}

func deleteOf(tx rules.StoredTransaction) syncer.Submission {
	return syncer.Submission{ID: commitID, Changes: []rules.Change{rules.DeleteTransaction{TxID: tx.ID, SeenVersion: tx.Version}}}
}

func previewSubmission(t *testing.T, s *syncer.Sync, sub syncer.Submission, seen rules.StoredTransaction) syncer.Preview {
	t.Helper()
	settings, err := s.ReadSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p, err := syncer.NewPreview(settings, sub, seen)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func byID(t *testing.T, s *syncer.Sync, id string) rules.StoredTransaction {
	t.Helper()
	r, err := s.TransactionsByID(t.Context(), []string{id})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(r.Transactions, func(tx rules.StoredTransaction) bool { return tx.ID == id })
	return r.Transactions[i]
}

func TestAnEditCarriesTheVersionSeenWhenItWasRead(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	dinner := byID(t, s, dinnerID)
	if _, err := s.Send(t.Context(), editOf(dinner, cashExpense("2026-11-11", 200_000))); err != nil {
		t.Fatal(err)
	}
	if c := onlyCommit(t, f); len(c.Targets) != 1 || c.Targets[0].Version == nil || *c.Targets[0].Version != dinner.Version {
		t.Errorf("目標 %+v，要版本 %d", c.Targets, dinner.Version)
	}
}

func TestATargetChangedOnAnotherDeviceIsAConflict(t *testing.T) {
	for name, change := range map[string]func(rules.StoredTransaction) syncer.Submission{
		"修改": func(tx rules.StoredTransaction) syncer.Submission {
			return editOf(tx, cashExpense("2026-11-11", 200_000))
		},
		"刪除": deleteOf,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeAPI(t)
			s := newSync(t, f, t.TempDir())
			seen := byID(t, s, dinnerID)
			seen.Version = 0
			_, err := s.Send(t.Context(), change(seen))
			var conflict *rules.ConflictError
			if !errors.As(err, &conflict) || conflict.TxID != dinnerID || conflict.Current != 1 {
				t.Errorf("錯誤 %v，要衝突", err)
			}
			if n := len(f.takeCommits()); n != 0 {
				t.Errorf("送出 %d 次", n)
			}
		})
	}
}

func TestATargetDeletedOnAnotherDeviceIsAConflict(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	seen := onlyTransaction(t, readMonth(t, s, november))
	_, err := s.Send(t.Context(), deleteOf(seen))
	var conflict *rules.ConflictError
	if !errors.As(err, &conflict) || conflict.TxID != seen.ID {
		t.Errorf("錯誤 %v，要衝突", err)
	}
}

func TestADeletedTransactionLeavesTheCachedMonth(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	if _, err := s.Send(t.Context(), deleteOf(byID(t, s, dinnerID))); err != nil {
		t.Fatal(err)
	}
	m := cachedMonth(t, s, november)
	if slices.ContainsFunc(m.Transactions, func(tx rules.StoredTransaction) bool { return tx.ID == dinnerID }) || summaryOf(m, "lunch") != 0 {
		t.Errorf("刪除後的 11 月 %+v", m)
	}
}

func lost(f *fakeAPI) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) {
		f.setVersion(10)
		panic(http.ErrAbortHandler)
	}
}

func TestAnEditWhoseAnswerWasLostIsNotAConflictWithItself(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	f.setVersion(9)
	dinner := byID(t, s, dinnerID)
	f.answer(lost(f), lost(f), lost(f), lost(f))
	if _, err := s.Send(t.Context(), editOf(dinner, cashExpense("2026-11-11", 200_000))); !isUnconfirmed(err) {
		t.Fatalf("錯誤 %v，要 UnconfirmedError", err)
	}
	s.ExpireCache()
	f.takePaths()
	f.takeCommits()
	f.answer(func(w http.ResponseWriter, _ *http.Request) { f.serve(w, http.StatusOK, "commit-200.json") })
	version, err := s.Send(t.Context(), editOf(dinner, cashExpense("2026-11-11", 200_000)))
	if err != nil || version != 10 {
		t.Errorf("版本 %d：%v", version, err)
	}
	if c := onlyCommit(t, f); c.LedgerVersion != 9 {
		t.Errorf("再送的帳本版本號 %d，要和第 1 次相同的 9", c.LedgerVersion)
	}
	if paths := f.takePaths(); !slices.Equal(paths, []string{"/api/commit"}) {
		t.Errorf("再送前讀了 %v", paths)
	}
}

func TestAnUnansweredEditTheWorkerNeverRecordedIsAssembledAgain(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	dinner := byID(t, s, dinnerID)
	f.answer(status(http.StatusBadGateway), f.stale(10))
	if _, err := s.Send(t.Context(), editOf(dinner, cashExpense("2026-11-11", 200_000))); err != nil {
		t.Fatal(err)
	}
	commits := f.takeCommits()
	if len(commits) != 3 || commits[1].LedgerVersion != commits[0].LedgerVersion || commits[2].LedgerVersion != 10 {
		t.Errorf("送出 %+v", commits)
	}
}

func TestAnUnansweredEditTheWorkerNeverRecordedFailsWithAKnownResult(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	dinner := byID(t, s, dinnerID)
	f.answer(status(http.StatusBadGateway), f.stale(10), status(http.StatusBadRequest))
	if _, err := s.Send(t.Context(), editOf(dinner, cashExpense("2026-11-11", 200_000))); err == nil || isUnconfirmed(err) {
		t.Errorf("錯誤 %v，要知道結果的錯誤", err)
	}
}

func TestAnUnansweredEditThatCannotBeSentAgainIsStillUnconfirmed(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	dinner := byID(t, s, dinnerID)
	down := status(http.StatusBadGateway)
	f.answer(down, down, down, down)
	if _, err := s.Send(t.Context(), editOf(dinner, cashExpense("2026-11-11", 200_000))); !isUnconfirmed(err) {
		t.Fatalf("錯誤 %v，要 UnconfirmedError", err)
	}
	f.srv.Close()
	if _, err := s.Send(t.Context(), editOf(dinner, cashExpense("2026-11-11", 200_000))); !isUnconfirmed(err) {
		t.Errorf("離線再送的錯誤 %v，要 UnconfirmedError", err)
	}
}

func TestAPreviewReplacesAnEditedTransaction(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	before := readMonth(t, s, november)
	lunch := onlyTransaction(t, before)
	p := previewSubmission(t, s, editOf(lunch, cashExpense("2026-11-10", 200_000)), lunch)
	m := p.Month(before, november)
	if got := onlyTransaction(t, m); got.ID != lunch.ID || got.Date != "2026-11-10" || summaryOf(m, "lunch") != 200_000 {
		t.Errorf("預覽的 11 月 %+v", m)
	}
}

func TestAPreviewTakesADeletedTransactionAway(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	before := readMonth(t, s, november)
	lunch := onlyTransaction(t, before)
	p := previewSubmission(t, s, deleteOf(lunch), lunch)
	m := p.Month(before, november)
	if len(m.Transactions) != 0 || summaryOf(m, "lunch") != 0 {
		t.Errorf("預覽的 11 月 %+v", m)
	}
	if again := p.Month(m, november); summaryOf(again, "lunch") != 0 {
		t.Errorf("已經刪除的月份又扣 1 次：%d", summaryOf(again, "lunch"))
	}
}

func TestAPreviewMovesAnEditedTransactionToItsNewMonth(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	before := readMonth(t, s, november)
	lunch := onlyTransaction(t, before)
	p := previewSubmission(t, s, editOf(lunch, cashExpense("2026-10-31", 200_000)), lunch)
	if m := p.Month(before, november); len(m.Transactions) != 0 || summaryOf(m, "lunch") != 0 {
		t.Errorf("11 月 %+v", m)
	}
	october := syncer.Month{Settings: before.Settings}
	if m := p.Month(october, "2026-10"); len(m.Transactions) != 1 || summaryOf(m, "lunch") != 200_000 {
		t.Errorf("10 月 %+v", m)
	}
	if !p.Touches(november) || !p.Touches("2026-10") {
		t.Error("預覽沒有碰到搬移前後的 2 個月")
	}
}

func TestAPreviewLeavesATransactionOfAnotherVersion(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	before := readMonth(t, s, november)
	lunch := onlyTransaction(t, before)
	p := previewSubmission(t, s, editOf(lunch, cashExpense("2026-11-11", 200_000)), lunch)
	newer := before
	newer.Transactions = slices.Clone(before.Transactions)
	newer.Transactions[0].Version++
	if m := p.Month(newer, november); summaryOf(m, "lunch") != 180_000 {
		t.Errorf("午餐 %d，要維持 180000", summaryOf(m, "lunch"))
	}
}

func fxExample(t *testing.T, s *syncer.Sync, kind rules.Kind) (rules.StoredTransaction, rules.Entry) {
	t.Helper()
	r, err := s.FxTransactions(t.Context(), "JPY")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(r.Transactions, func(tx rules.StoredTransaction) bool { return tx.Kind == string(kind) })
	e, err := rules.Decode(r.Transactions[i])
	if err != nil {
		t.Fatal(err)
	}
	return r.Transactions[i], e
}

func fxSettings(t *testing.T, s *syncer.Sync) rules.Settings {
	t.Helper()
	settings, err := s.ReadSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings.PaymentAccounts = append(settings.PaymentAccounts, rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true})
	return settings
}

func previewedRow(t *testing.T, s *syncer.Sync, tx rules.StoredTransaction, e rules.Entry) rules.StoredTransaction {
	t.Helper()
	p, err := syncer.NewPreview(fxSettings(t, s), editOf(tx, e), tx)
	if err != nil {
		t.Fatal(err)
	}
	return onlyTransaction(t, p.Month(syncer.Month{Transactions: []rules.StoredTransaction{tx}}, november))
}

func TestAPreviewOfAForeignPaymentKeepsItsFxCost(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*rules.Expense)
		amount int64
	}{
		"改備註":   {func(e *rules.Expense) { e.Note = "車站" }, 290_000},
		"金額變兩倍": {func(e *rules.Expense) { e.Amount *= 2 }, 580_000},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSync(t, newFakeAPI(t), t.TempDir())
			ramen, entry := fxExample(t, s, rules.KindExpense)
			e := entry.(rules.Expense)
			c.change(&e)
			if got := previewedRow(t, s, ramen, e); got.Postings[0].Amount != c.amount || got.Postings[0].IsEstimate {
				t.Errorf("預覽 %+v，要 %d", got.Postings, c.amount)
			}
		})
	}
}

func TestAPreviewOfAPaymentThatCostNothingNeedsNoMarketRate(t *testing.T) {
	s := newSync(t, newFakeAPI(t), t.TempDir())
	ramen, entry := fxExample(t, s, rules.KindExpense)
	e := entry.(rules.Expense)
	e.Amount = 1000
	ramen.Input = []byte(strings.Replace(strings.Replace(string(ramen.Input), "1000000", "1000", 1), "21340000", "null", 1))
	one, minusOne := int64(1000), int64(-1000)
	ramen.Postings[0].Amount, ramen.Postings[0].OrigAmount = 0, &one
	ramen.Postings[1].Amount, ramen.Postings[1].OrigAmount = 0, &minusOne
	e.Note = "車站"
	if got := previewedRow(t, s, ramen, e); got.PendingFill || got.Postings[0].Amount != 0 {
		t.Errorf("預覽 %+v", got)
	}
}

func TestAPreviewOfAnExchangeKeepsBothAmounts(t *testing.T) {
	s := newSync(t, newFakeAPI(t), t.TempDir())
	exchange, entry := fxExample(t, s, rules.KindTransfer)
	e := entry.(rules.Transfer)
	e.Note = "機場"
	got := previewedRow(t, s, exchange, e)
	if got.Postings[0].Amount != 14_500_000 || *got.Postings[0].OrigAmount != 50_000_000 {
		t.Errorf("預覽 %+v", got.Postings)
	}
}

func TestAPreviewOfANewDateWithoutItsMarketRateWaitsForIt(t *testing.T) {
	s := newSync(t, newFakeAPI(t), t.TempDir())
	r, err := s.EstimateTransactions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ramen := r.Transactions[0]
	entry, err := rules.Decode(ramen)
	if err != nil {
		t.Fatal(err)
	}
	e := entry.(rules.Expense)
	e.Date = "2026-11-10"
	if got := previewedRow(t, s, ramen, e); !got.PendingFill {
		t.Errorf("預覽 %+v", got)
	}
}
