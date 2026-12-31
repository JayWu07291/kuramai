package ledger

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

type failingQuerier struct {
	inner querier
	fail  func(sql string) error
	seen  *[]string
}

func (f *failingQuerier) Query(ctx context.Context, sql string, args ...any) (sqlite.Rows, error) {
	if f.seen != nil {
		*f.seen = append(*f.seen, sql)
	}
	if f.fail != nil {
		if err := f.fail(sql); err != nil {
			return sqlite.Rows{}, err
		}
	}
	return f.inner.Query(ctx, sql, args...)
}

type writerMode struct {
	name      string
	otherConn bool
}

var writerModes = []writerMode{
	{name: "same_store", otherConn: false},
	{name: "second_connection", otherConn: true},
}

func openStoreAndWriter(t *testing.T, otherConn bool) (*Store, *Store) {
	t.Helper()
	s, path := newStore(t)
	if otherConn {
		return s, openAt(t, path, OpenOptions{})
	}
	return s, s
}

func runForEachWriter(t *testing.T, fn func(t *testing.T, s, writer *Store)) {
	t.Helper()
	for _, mode := range writerModes {
		t.Run(mode.name, func(t *testing.T) {
			s, writer := openStoreAndWriter(t, mode.otherConn)
			fn(t, s, writer)
		})
	}
}

func onReadStep(s *Store, trigger readStep, maxTriggers int, fn func(hit int)) *int {
	rounds := 0
	hits := 0
	s.afterReadStep = func(step readStep) {
		if step == stepSettings {
			rounds++
		}
		if step == trigger && (maxTriggers <= 0 || hits < maxTriggers) {
			hits++
			if fn != nil {
				fn(hits)
			}
		}
	}
	return &rounds
}

func onReadStepOnce(s *Store, trigger readStep, fn func()) *int {
	return onReadStep(s, trigger, 1, func(int) { fn() })
}

func countReadRounds(s *Store) *int {
	return onReadStep(s, "", 0, nil)
}

func recordQueries(s *Store) *[]string {
	return failQueries(s, nil)
}

func failQueries(s *Store, fail func(sql string) error) *[]string {
	var seen []string
	s.wrapQuerier = func(inner querier) querier {
		return &failingQuerier{inner: inner, fail: fail, seen: &seen}
	}
	return &seen
}

func merchantName(set rules.Settings, id string) string {
	for _, m := range set.Merchants {
		if m.ID == id {
			return m.Name
		}
	}
	return ""
}

func TestOpenAssignsNonZeroPrefixedDistinctStoreIDs(t *testing.T) {
	t.Parallel()
	s1, _ := newStore(t)
	s2, _ := newStore(t)
	if s1.id == 0 || s2.id == 0 {
		t.Fatalf("StoreID 不得為 0：s1=%d s2=%d", s1.id, s2.id)
	}
	if s1.id == s2.id {
		t.Fatalf("同程序兩次 Open 不得共用 StoreID：%d", s1.id)
	}
	if s1.id>>storeIDCounterBits == 0 || s2.id>>storeIDCounterBits == 0 {
		t.Fatalf("StoreID 必須帶有非零隨機前綴：s1=%x s2=%x", s1.id, s2.id)
	}

	var procA, procB storeIDGenerator
	idA := procA.next()
	idB := procB.next()
	if idA == 0 || idB == 0 || idA == idB {
		t.Fatalf("獨立產生器的首個 StoreID 必須非零且互異：procA=%x procB=%x", idA, idB)
	}
	stampA := view.NewReadStamp(idA, 1, 1)
	stampB := view.NewReadStamp(idB, 1, 1)
	if stampA.IsZero() || stampB.IsZero() || stampA.SameStore(stampB) {
		t.Fatalf("跨程序首個實例不得視為同一個帳本：A=%+v B=%+v", stampA, stampB)
	}
	if c, ok := stampA.Compare(stampB); ok || c != 0 {
		t.Fatalf("跨程序首個實例標記不得比較：Compare=(%d, %v)", c, ok)
	}

	rollover := storeIDGenerator{prefix: 42, seq: storeIDCounterMask}
	rolled := rollover.next()
	if rolled == 0 || rolled>>storeIDCounterBits == 0 || rolled>>storeIDCounterBits == 42 || rolled&storeIDCounterMask != 1 {
		t.Fatalf("序號滿溢應切換新非零前綴並重設序號：got=%x", rolled)
	}
}

func TestReadMonthStampKeepsGenerationOnCommitAndAdvancesVersion(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}

	before, err := s.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if before.Stamp.Generation != 1 || before.Stamp.Version != 1 {
		t.Fatalf("寫入前標記 = %+v，要 Generation 1、Version 1", before.Stamp)
	}

	mustCommit(t, s, at(1), rules.Rates{}, spend("tx-1", "2026-11-02", "cash", 120*k, at(1)))

	after, err := s.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if after.Stamp.StoreID != before.Stamp.StoreID || after.Stamp.Generation != 1 || after.Stamp.Version != 2 {
		t.Fatalf("一般寫入後標記 = %+v，要同 StoreID、Generation 1、Version 2", after.Stamp)
	}
	if c, ok := after.Stamp.Compare(before.Stamp); !ok || c <= 0 {
		t.Fatalf("Compare = (%d, %v)，要 (>0, true)", c, ok)
	}
}

func TestReadMonthIdentifiesSameVersionSnapshotSwapFromSixToFiveTransactions(t *testing.T) {
	t.Parallel()
	remote, _ := newStore(t)
	mustCommit(t, remote, at(1), rules.Rates{}, spend("remote-1", "2026-11-02", "cash", 100*k, at(1)))
	raw, remoteVer, err := remote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	if remoteVer != 2 {
		t.Fatalf("遠端快照版本 = %d，要 2", remoteVer)
	}

	local, _ := newStore(t)
	mustCommit(t, local, at(1), rules.Rates{},
		spend("local-1", "2026-11-02", "cash", 120*k, at(1)),
		spend("local-2", "2026-11-03", "cash", 180*k, at(2)),
	)
	if n, err := local.LiveTxCount(bg); err != nil || n != 6 {
		t.Fatalf("替換前存活交易 = %d（%v），要 6", n, err)
	}

	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}
	before, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if before.Stamp.Generation != 1 || before.Stamp.Version != 2 || before.Home.Expense != 300*k {
		t.Fatalf("替換前結果 Stamp=%+v Expense=%d，要 Gen 1、Ver 2、支出 300", before.Stamp, before.Home.Expense/k)
	}

	_, newVer := mustSwapSnapshot(t, local, raw)
	if newVer != 2 {
		t.Fatalf("替換後版本 = %d，要同版號 2", newVer)
	}
	if n, err := local.LiveTxCount(bg); err != nil || n != 5 {
		t.Fatalf("替換後存活交易 = %d（%v），要 5", n, err)
	}

	after, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if after.Stamp.Generation != 2 || after.Stamp.Version != 2 {
		t.Fatalf("同版號替換後標記 = %+v，要 Generation 2、Version 2", after.Stamp)
	}
	if after.Home.Expense != 100*k || after.Budget.TotalSpent != 100*k {
		t.Fatalf("替換後月資料 Expense=%d BudgetSpent=%d，要 100", after.Home.Expense/k, after.Budget.TotalSpent/k)
	}
	if c, ok := after.Stamp.Compare(before.Stamp); !ok || c <= 0 {
		t.Fatalf("同版號替換後 Compare = (%d, %v)，要 (>0, true)", c, ok)
	}
}

func TestReadMonthIdentifiesVersionRollbackAfterSnapshotSwap(t *testing.T) {
	t.Parallel()
	raw, remoteVer := remoteSnapshot(t)
	if remoteVer != 2 {
		t.Fatalf("遠端快照版本 = %d，要 2", remoteVer)
	}

	local, _ := newStore(t)
	mustCommit(t, local, at(1), rules.Rates{}, spend("local-1", "2026-11-02", "cash", 100*k, at(1)))
	mustCommit(t, local, at(2), rules.Rates{}, spend("local-2", "2026-11-03", "cash", 200*k, at(2)))
	mustCommit(t, local, at(3), rules.Rates{}, spend("local-3", "2026-11-04", "cash", 300*k, at(3)))

	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}
	before, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if before.Stamp.Generation != 1 || before.Stamp.Version != 4 {
		t.Fatalf("回退前標記 = %+v，要 Gen 1、Ver 4", before.Stamp)
	}

	mustSwapSnapshot(t, local, raw)

	after, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if after.Stamp.Generation != 2 || after.Stamp.Version != 2 {
		t.Fatalf("版號倒退後標記 = %+v，要 Gen 2、Ver 2", after.Stamp)
	}
	if c, ok := after.Stamp.Compare(before.Stamp); !ok || c <= 0 {
		t.Fatalf("世代較高應勝過舊世代高版號：Compare = (%d, %v)，要 (>0, true)", c, ok)
	}
}

func TestFailedVerifyAndSwapDoesNotIncrementGeneration(t *testing.T) {
	t.Parallel()
	raw, _ := remoteSnapshot(t)
	local, _ := newStore(t)
	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}

	before, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := local.VerifyAndSwap(bg, []byte("not a sqlite file"), userVersion, nil); err == nil {
		t.Fatal("損壞快照應失敗")
	}
	wrongVer := before.Stamp.Version + 99
	if _, _, err := local.VerifyAndSwap(bg, raw, userVersion, &wrongVer); !errors.Is(err, view.ErrVersionConflict) {
		t.Fatalf("預期版本不符應回傳 ErrVersionConflict，得到 %v", err)
	}
	if _, _, err := local.VerifyAndSwap(bg, newerSnapshot(t), userVersion, nil); !errors.Is(err, view.ErrUnsupportedUserVersion) {
		t.Fatalf("較新 user_version 應回傳 ErrUnsupportedUserVersion，得到 %v", err)
	}

	after, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if after.Stamp != before.Stamp {
		t.Fatalf("替換失敗後標記變成 %+v，要維持 %+v", after.Stamp, before.Stamp)
	}

	badRemote, _ := newStore(t)
	if _, err := badRemote.db.Execute(bg, "PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	badRaw, _, err := badRemote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	reopenFailStore, _ := newStore(t)
	if _, _, err := reopenFailStore.VerifyAndSwap(bg, badRaw, 2, nil); !errors.Is(err, view.ErrUnsupportedUserVersion) {
		t.Fatalf("重開失敗應回傳 ErrUnsupportedUserVersion，得到 %v", err)
	}
	if reopenFailStore.generation != 1 {
		t.Fatalf("重開失敗後 generation = %d，要維持 1", reopenFailStore.generation)
	}
	if _, err := reopenFailStore.ReadMonth(bg, req); !errors.Is(err, sqlite.ErrClosed) {
		t.Fatalf("重開失敗後 ReadMonth 應回傳 sqlite.ErrClosed，得到 %v", err)
	}
}

func TestVerifyAndSwapIncrementsGenerationWhenTrailingVersionQueryFails(t *testing.T) {
	t.Parallel()
	remote, remotePath := newStore(t)
	if _, err := remote.db.Execute(bg, "DROP TABLE ledger_meta"); err != nil {
		t.Fatal(err)
	}
	if err := checkpoint(bg, remote.db); err != nil {
		t.Fatal(err)
	}
	if err := remote.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(remotePath)
	if err != nil {
		t.Fatal(err)
	}

	local, _ := newStore(t)
	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}
	before, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}

	backup, _, err := local.VerifyAndSwap(bg, raw, userVersion, nil)
	if err == nil {
		t.Fatal("缺少 ledger_meta 時尾端版本查詢應失敗")
	}
	if backup == "" {
		t.Fatal("已替換重開成功應回傳備份路徑")
	}
	if local.generation != 2 {
		t.Fatalf("替換並重開成功後即使尾端查詢失敗，generation 仍應遞增為 2，實際 %d", local.generation)
	}

	if _, err := local.db.Execute(bg, "CREATE TABLE ledger_meta (id INTEGER PRIMARY KEY CHECK (id = 1), ledger_version INTEGER NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := local.db.Execute(bg, "INSERT INTO ledger_meta (id, ledger_version) VALUES (1, 1)"); err != nil {
		t.Fatal(err)
	}
	after, err := local.ReadMonth(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if after.Stamp.Generation != 2 || after.Stamp.Version != 1 {
		t.Fatalf("後續讀取應看到新世代標記：%+v", after.Stamp)
	}
	if c, ok := after.Stamp.Compare(before.Stamp); !ok || c <= 0 {
		t.Fatalf("新世代標記應大於替換前標記：Compare=(%d, %v)", c, ok)
	}
}

func testReadMonthRetriesOnMidRoundCommit(t *testing.T, otherConn bool) {
	t.Helper()
	for _, interruptAt := range []readStep{stepSettings, stepHomeMonth} {
		t.Run(string(interruptAt), func(t *testing.T) {
			s, writer := openStoreAndWriter(t, otherConn)
			mustCommit(t, s, at(1), rules.Rates{},
				rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "舊麵店"}},
				rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
				rules.NewTransaction{TxID: "tx-1", CreatedAt: at(1), Entry: rules.Expense{
					Date: "2026-11-02", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
					Item: "陽春麵", Amount: 100 * k, Currency: "TWD",
				}},
			)

			rounds := onReadStepOnce(s, interruptAt, func() {
				mustCommit(t, writer, at(2), rules.Rates{},
					rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "新麵館"}},
					rules.SaveBudget{Budget: rules.Budget{Total: 2000 * k}},
					rules.NewTransaction{TxID: "tx-2", CreatedAt: at(2), Entry: rules.Expense{
						Date: "2026-11-03", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
						Item: "牛肉麵", Amount: 250 * k, Currency: "TWD",
					}},
				)
			})

			got, err := s.ReadMonth(bg, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
			if err != nil {
				t.Fatal(err)
			}
			if *rounds != 2 {
				t.Fatalf("執行了 %d 輪，要 2 輪", *rounds)
			}
			if got.Stamp.Generation != 1 || got.Stamp.Version != 3 {
				t.Fatalf("標記 = %+v，要 Gen 1、Ver 3", got.Stamp)
			}
			if got.Home.Expense != 350*k || got.Budget.TotalSpent != 350*k || got.Budget.TotalLimit != 2000*k {
				t.Fatalf("交易支出=%d、預算已花=%d、預算上限=%d，要 350、350、2000", got.Home.Expense/k, got.Budget.TotalSpent/k, got.Budget.TotalLimit/k)
			}
			if name := merchantName(got.Settings, "m1"); name != "新麵館" {
				t.Fatalf("設定店家 = %q，要「新麵館」", name)
			}
			if got.Home.Days[0].Transactions[0].MerchantName != "新麵館" {
				t.Fatalf("交易列店家 = %q，要「新麵館」", got.Home.Days[0].Transactions[0].MerchantName)
			}
		})
	}
}

func TestReadMonthRetriesWhenSameStoreCommitsMidRound(t *testing.T) {
	t.Parallel()
	testReadMonthRetriesOnMidRoundCommit(t, false)
}

func TestReadMonthRetriesWhenSameVersionSnapshotSwapsMidRound(t *testing.T) {
	t.Parallel()
	remote, _ := newStore(t)
	mustCommit(t, remote, at(1), rules.Rates{},
		rules.SaveBudget{Budget: rules.Budget{Total: 500 * k}},
		spend("remote-1", "2026-11-02", "cash", 100*k, at(1)),
	)
	raw, remoteVer, err := remote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}

	local, _ := newStore(t)
	mustCommit(t, local, at(1), rules.Rates{},
		rules.SaveBudget{Budget: rules.Budget{Total: 1500 * k}},
		spend("local-1", "2026-11-02", "cash", 120*k, at(1)),
		spend("local-2", "2026-11-03", "cash", 180*k, at(2)),
	)
	if ver, err := local.LedgerVersion(bg); err != nil || ver != remoteVer {
		t.Fatalf("雙方版本應同為 %d，本機為 %d（%v）", remoteVer, ver, err)
	}

	rounds := onReadStepOnce(local, stepHomeMonth, func() {
		mustSwapSnapshot(t, local, raw)
	})

	got, err := local.ReadMonth(bg, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
	if err != nil {
		t.Fatal(err)
	}
	if *rounds != 2 {
		t.Fatalf("執行了 %d 輪，要 2 輪", *rounds)
	}
	if got.Stamp.Generation != 2 || got.Stamp.Version != remoteVer {
		t.Fatalf("標記 = %+v，要 Gen 2、Ver %d", got.Stamp, remoteVer)
	}
	if got.Home.Expense != 100*k || got.Budget.TotalSpent != 100*k || got.Budget.TotalLimit != 500*k {
		t.Fatalf("同版號替換後不可拼出舊交易配新預算：Expense=%d BudgetSpent=%d BudgetLimit=%d", got.Home.Expense/k, got.Budget.TotalSpent/k, got.Budget.TotalLimit/k)
	}
}

func TestReadMonthRetriesWhenSecondSQLiteConnectionWritesMidRound(t *testing.T) {
	t.Parallel()
	testReadMonthRetriesOnMidRoundCommit(t, true)
}

func TestReadMonthConcurrentWritesAlwaysYieldSingleVersionSnapshot(t *testing.T) {
	t.Parallel()
	s, other := openStoreAndWriter(t, true)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "v2"}},
		rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
		rules.NewTransaction{TxID: "tx-0", CreatedAt: at(1), Entry: rules.Expense{
			Date: "2026-11-02", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
			Item: "餐費", Amount: 100 * k, Currency: "TWD",
		}},
	)

	expectedByVersion := map[int64]struct {
		expense int64
		limit   int64
		name    string
	}{
		2: {expense: 100 * k, limit: 1000 * k, name: "v2"},
	}
	for i := 1; i <= 6; i++ {
		expectedByVersion[int64(2+i)] = struct {
			expense int64
			limit   int64
			name    string
		}{
			expense: int64(100+i*50) * k,
			limit:   int64(1000+i*100) * k,
			name:    fmt.Sprintf("step-%d", i),
		}
	}

	var done atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer done.Store(true)
		for i := 1; i <= 6; i++ {
			writer := s
			if i%2 == 0 {
				writer = other
			}
			want := expectedByVersion[int64(2+i)]
			res, err := writer.Commit(bg, []rules.Change{
				rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: want.name}},
				rules.SaveBudget{Budget: rules.Budget{Total: want.limit}},
				rules.NewTransaction{TxID: fmt.Sprintf("tx-%d", i), CreatedAt: at(i + 1), Entry: rules.Expense{
					Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
					Item: "餐費", Amount: 50 * k, Currency: "TWD",
				}},
			}, at(i+1), rules.Rates{})
			if err != nil {
				t.Errorf("背景寫入 #%d 失敗：%v", i, err)
				return
			}
			if res.LedgerVersion != int64(2+i) {
				t.Errorf("背景寫入 #%d 版本 = %d，要 %d", i, res.LedgerVersion, 2+i)
				return
			}
		}
	}()

	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}
	for !done.Load() {
		got, err := s.ReadMonth(bg, req)
		if errors.Is(err, view.ErrVersionConflict) {
			continue
		}
		if err != nil {
			t.Fatalf("併發讀取出現非預期錯誤：%v", err)
		}
		want, ok := expectedByVersion[got.Stamp.Version]
		if !ok {
			t.Fatalf("非預期版本 %d", got.Stamp.Version)
		}
		if got.Home.Expense != got.Budget.TotalSpent || got.Home.Expense != want.expense || got.Budget.TotalLimit != want.limit || merchantName(got.Settings, "m1") != want.name {
			t.Fatalf("版本 %d 結果混合不同版本：got=(exp=%d spent=%d limit=%d name=%q)，want=(exp=%d limit=%d name=%q)",
				got.Stamp.Version, got.Home.Expense/k, got.Budget.TotalSpent/k, got.Budget.TotalLimit/k, merchantName(got.Settings, "m1"),
				want.expense/k, want.limit/k, want.name)
		}
	}
	wg.Wait()
}

func TestReadMonthDiscardsRoundErrorWhenStampChanges(t *testing.T) {
	t.Parallel()
	injected := errors.New("simulated mid-round read error")

	t.Run("recovers on next stable round", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, other, at(1), rules.Rates{}, spend("tx-1", "2026-11-02", "cash", 150*k, at(1)))
		})
		failQueries(s, func(sql string) error {
			if *rounds == 1 && strings.Contains(sql, "FROM transactions") {
				return injected
			}
			return nil
		})

		got, err := s.ReadMonth(bg, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
		if err != nil {
			t.Fatalf("衝突輪的錯誤應捨棄並重試成功，得到 %v", err)
		}
		if *rounds != 2 || got.Stamp.Version != 2 || got.Home.Expense != 150*k {
			t.Fatalf("rounds=%d Stamp=%+v Expense=%d，要 2 輪、Ver 2、支出 150", *rounds, got.Stamp, got.Home.Expense/k)
		}
	})

	t.Run("exhausted conflicts return ErrVersionConflict instead of discarded round error", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepSettings, 0, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 10*k, at(hit)))
		})
		failQueries(s, func(sql string) error {
			if strings.Contains(sql, "FROM transactions") {
				return injected
			}
			return nil
		})

		got, err := s.ReadMonth(bg, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
		if !errors.Is(err, view.ErrVersionConflict) {
			t.Fatalf("持續衝突應回傳 ErrVersionConflict 而非被捨棄的錯誤，得到 %v", err)
		}
		if errors.Is(err, injected) {
			t.Fatal("衝突輪的錯誤不得外洩")
		}
		if !got.Stamp.IsZero() || *rounds != MaxReadAttempts {
			t.Fatalf("rounds=%d Stamp=%+v，要 %d 輪與零值標記", *rounds, got.Stamp, MaxReadAttempts)
		}
	})
}

func TestReadMonthReturnsErrorWithoutRetryWhenStampIsStable(t *testing.T) {
	t.Parallel()
	t.Run("invalid month", func(t *testing.T) {
		s, _ := newStore(t)
		rounds := countReadRounds(s)
		_, err := s.ReadMonth(bg, view.MonthRequest{Month: "bad-month", Today: "2026-11-10"})
		if err == nil {
			t.Fatal("無效月份應回傳錯誤")
		}
		if *rounds != 1 {
			t.Fatalf("版本穩定時不應重試，執行了 %d 輪", *rounds)
		}
	})

	t.Run("stable query error", func(t *testing.T) {
		s, _ := newStore(t)
		injected := errors.New("stable read failure")
		rounds := countReadRounds(s)
		failQueries(s, func(sql string) error {
			if strings.Contains(sql, "FROM transactions") {
				return injected
			}
			return nil
		})
		_, err := s.ReadMonth(bg, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
		if !errors.Is(err, injected) {
			t.Fatalf("版本穩定時應直接回傳原始錯誤，得到 %v", err)
		}
		if *rounds != 1 {
			t.Fatalf("版本穩定時不應重試，執行了 %d 輪", *rounds)
		}
	})
}

func TestReadMonthRetryProducesNoWritesOrSideEffects(t *testing.T) {
	t.Parallel()
	s, other := openStoreAndWriter(t, true)
	seenSQL := recordQueries(s)
	rounds := onReadStep(s, stepSettings, 2, func(hit int) {
		mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 10*k, at(hit)))
	})

	got, err := s.ReadMonth(bg, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
	if err != nil {
		t.Fatal(err)
	}
	if *rounds != 3 || got.Stamp.Version != 3 {
		t.Fatalf("rounds=%d Version=%d，要 3 輪與版本 3", *rounds, got.Stamp.Version)
	}
	if len(*seenSQL) == 0 {
		t.Fatal("應記錄到讀取 SQL")
	}
	for _, sql := range *seenSQL {
		fields := strings.Fields(sql)
		if len(fields) == 0 || !strings.EqualFold(fields[0], "SELECT") {
			t.Fatalf("讀取重試執行了非唯讀 SQL：%s", sql)
		}
	}
	if v, err := s.LedgerVersion(bg); err != nil || v != 3 {
		t.Fatalf("重試後版本 = %d（%v），要 3", v, err)
	}
	if n, err := s.LiveTxCount(bg); err != nil || n != 6 {
		t.Fatalf("重試後交易數 = %d（%v），要 6", n, err)
	}
}

func TestOneShotAndStepByStepShareFourAttemptLimit(t *testing.T) {
	t.Parallel()
	if MaxReadAttempts != 4 {
		t.Fatalf("MaxReadAttempts = %d，要 4", MaxReadAttempts)
	}
	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}

	t.Run("one-shot exhausts after 4 rounds", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepHomeMonth, 0, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 10*k, at(hit)))
		})
		_, err := s.ReadMonth(bg, req)
		if !errors.Is(err, view.ErrVersionConflict) {
			t.Fatalf("持續衝突應回傳 ErrVersionConflict，得到 %v", err)
		}
		if *rounds != 4 {
			t.Fatalf("一次完成執行了 %d 輪，要 4 輪", *rounds)
		}
	})

	t.Run("step-by-step exhausts after 4 rounds and stops", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepHomeMonth, 0, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 10*k, at(hit)))
		})
		op := s.StartMonthRead(req)
		for step := 1; step <= 4; step++ {
			got, retry, err := op.Step(bg)
			wantRetry := step < 4
			if !errors.Is(err, view.ErrVersionConflict) || retry != wantRetry || !got.Stamp.IsZero() {
				t.Fatalf("第 %d 輪得到 retry=%v err=%v stamp=%+v，要 retry=%v ErrVersionConflict 零值標記", step, retry, err, got.Stamp, wantRetry)
			}
			if *rounds != step {
				t.Fatalf("第 %d 輪後共執行 %d 輪，要 %d 輪", step, *rounds, step)
			}
		}
		_, retry, err := op.Step(bg)
		if retry || !errors.Is(err, view.ErrVersionConflict) || *rounds != 4 {
			t.Fatalf("用盡後再呼叫 Step 不得執行第 5 輪：retry=%v err=%v rounds=%d", retry, err, *rounds)
		}
	})

	t.Run("step-by-step succeeds on fourth round", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepHomeMonth, 3, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 20*k, at(hit)))
		})
		op := s.StartMonthRead(req)
		for step := 1; step <= 3; step++ {
			_, retry, err := op.Step(bg)
			if !retry || !errors.Is(err, view.ErrVersionConflict) {
				t.Fatalf("第 %d 輪要 retry=true 與 ErrVersionConflict，得到 retry=%v err=%v", step, retry, err)
			}
		}
		got, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 4 輪應成功，得到 retry=%v err=%v", retry, err)
		}
		if *rounds != 4 || got.Stamp.Version != 4 || got.Home.Expense != 60*k {
			t.Fatalf("第 4 輪結果 rounds=%d Stamp=%+v Expense=%d，要 4 輪、Ver 4、支出 60", *rounds, got.Stamp, got.Home.Expense/k)
		}
		again, retry, err := op.Step(bg)
		if retry || err != nil || *rounds != 4 || again.Stamp != got.Stamp {
			t.Fatalf("成功後再呼叫 Step 不得重跑：retry=%v err=%v rounds=%d stamp=%+v", retry, err, *rounds, again.Stamp)
		}
	})

	t.Run("step and run share remaining attempts on same op", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepHomeMonth, 0, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 10*k, at(hit)))
		})
		op := s.StartMonthRead(req)
		for range 2 {
			_, retry, err := op.Step(bg)
			if !retry || !errors.Is(err, view.ErrVersionConflict) {
				t.Fatalf("前兩輪應回傳可重試衝突，得到 retry=%v err=%v", retry, err)
			}
		}
		_, err := op.Run(bg)
		if !errors.Is(err, view.ErrVersionConflict) || *rounds != 4 {
			t.Fatalf("共用次數上限應共執行 4 輪，得到 err=%v rounds=%d", err, *rounds)
		}
	})
}

func TestReadMonthAndStepStopImmediatelyWhenContextIsCanceled(t *testing.T) {
	t.Parallel()
	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}

	t.Run("pre-canceled context runs zero rounds", func(t *testing.T) {
		s, _ := newStore(t)
		steps := 0
		s.afterReadStep = func(readStep) {
			steps++
		}
		ctx, cancel := context.WithCancel(bg)
		cancel()
		_, err := s.ReadMonth(ctx, req)
		if !errors.Is(err, context.Canceled) || steps != 0 {
			t.Fatalf("已取消的 context 應立即停止且不查帳：err=%v steps=%d", err, steps)
		}
	})

	t.Run("canceled mid-round does not retry even after conflict", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		ctx, cancel := context.WithCancel(bg)
		rounds := onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, other, at(1), rules.Rates{}, spend("tx-1", "2026-11-02", "cash", 50*k, at(1)))
			cancel()
		})
		_, err := s.ReadMonth(ctx, req)
		if !errors.Is(err, context.Canceled) || *rounds != 1 {
			t.Fatalf("輪內取消不得重試：err=%v rounds=%d", err, *rounds)
		}
	})

	t.Run("canceled between step calls stops without further queries", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		ctx, cancel := context.WithCancel(bg)
		rounds := onReadStep(s, stepHomeMonth, 0, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 50*k, at(hit)))
		})
		op := s.StartMonthRead(req)
		_, retry, err := op.Step(ctx)
		if !retry || !errors.Is(err, view.ErrVersionConflict) || *rounds != 1 {
			t.Fatalf("第 1 輪應回傳可重試衝突：retry=%v err=%v rounds=%d", retry, err, *rounds)
		}
		cancel()
		_, retry, err = op.Step(ctx)
		if retry || !errors.Is(err, context.Canceled) || *rounds != 1 {
			t.Fatalf("取消後下一輪不得重試或查帳：retry=%v err=%v rounds=%d", retry, err, *rounds)
		}
	})
}

func TestReadOpSerializesConcurrentStepAndRunCalls(t *testing.T) {
	t.Parallel()
	req := view.MonthRequest{Month: "2026-11", Today: "2026-11-10"}

	t.Run("exhausted conflicts never exceed MaxReadAttempts", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepHomeMonth, 0, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 10*k, at(hit)))
		})

		op := s.StartMonthRead(req)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				for {
					got, retry, err := op.Step(bg)
					if !errors.Is(err, view.ErrVersionConflict) || !got.Stamp.IsZero() {
						t.Errorf("Step 應回傳 ErrVersionConflict 與零值標記：retry=%v err=%v stamp=%+v", retry, err, got.Stamp)
						return
					}
					if !retry {
						return
					}
				}
			}()
			go func() {
				defer wg.Done()
				<-start
				got, err := op.Run(bg)
				if !errors.Is(err, view.ErrVersionConflict) || !got.Stamp.IsZero() {
					t.Errorf("Run 應回傳 ErrVersionConflict 與零值標記：err=%v stamp=%+v", err, got.Stamp)
				}
			}()
		}
		close(start)
		wg.Wait()

		if *rounds != MaxReadAttempts {
			t.Fatalf("併發呼叫共執行了 %d 輪，上限為 %d 輪", *rounds, MaxReadAttempts)
		}
	})

	t.Run("concurrent callers converge on final consistent result", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepHomeMonth, 2, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 20*k, at(hit)))
		})

		op := s.StartMonthRead(req)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				for {
					got, retry, err := op.Step(bg)
					if retry {
						if !errors.Is(err, view.ErrVersionConflict) || !got.Stamp.IsZero() {
							t.Errorf("可重試結果異常：err=%v stamp=%+v", err, got.Stamp)
							return
						}
						continue
					}
					if err != nil || got.Stamp.Version != 3 || got.Home.Expense != 40*k || got.Budget.TotalSpent != 40*k {
						t.Errorf("Step 最終結果不符：err=%v stamp=%+v expense=%d spent=%d", err, got.Stamp, got.Home.Expense/k, got.Budget.TotalSpent/k)
					}
					return
				}
			}()
			go func() {
				defer wg.Done()
				<-start
				got, err := op.Run(bg)
				if err != nil || got.Stamp.Version != 3 || got.Home.Expense != 40*k || got.Budget.TotalSpent != 40*k {
					t.Errorf("Run 最終結果不符：err=%v stamp=%+v expense=%d spent=%d", err, got.Stamp, got.Home.Expense/k, got.Budget.TotalSpent/k)
				}
			}()
		}
		close(start)
		wg.Wait()

		if *rounds != 3 {
			t.Fatalf("併發呼叫應共執行 3 輪，實際 %d 輪", *rounds)
		}
	})
}

func TestReadOpPrioritizesGenerationConflictWhenTrailingStampFails(t *testing.T) {
	t.Parallel()
	remote, remotePath := newStore(t)
	if _, err := remote.db.Execute(bg, "DROP TABLE ledger_meta"); err != nil {
		t.Fatal(err)
	}
	if err := checkpoint(bg, remote.db); err != nil {
		t.Fatal(err)
	}
	if err := remote.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(remotePath)
	if err != nil {
		t.Fatal(err)
	}

	local, _ := newStore(t)
	injected := errors.New("stale round query error")
	rounds := onReadStepOnce(local, stepSettings, func() {
		backup, _, swapErr := local.VerifyAndSwap(bg, raw, userVersion, nil)
		if swapErr == nil || backup == "" || local.generation != 2 {
			t.Errorf("替換為缺少 ledger_meta 的帳本應重開並遞增 generation：backup=%q gen=%d err=%v", backup, local.generation, swapErr)
		}
	})
	failQueries(local, func(sql string) error {
		if *rounds == 1 && strings.Contains(sql, "FROM transactions") {
			return injected
		}
		return nil
	})

	op := local.StartMonthRead(view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
	got, retry, err := op.Step(bg)
	if !retry || !errors.Is(err, view.ErrVersionConflict) || errors.Is(err, injected) || !got.Stamp.IsZero() {
		t.Fatalf("第 1 輪世代改變即使尾端標記查詢失敗也應捨棄舊錯誤並重試：retry=%v err=%v stamp=%+v", retry, err, got.Stamp)
	}

	got, retry, err = op.Step(bg)
	if retry || err == nil || errors.Is(err, view.ErrVersionConflict) || errors.Is(err, injected) || !strings.Contains(err.Error(), "ledger_meta") || !got.Stamp.IsZero() {
		t.Fatalf("第 2 輪應回傳新帳本缺少 ledger_meta 的錯誤：retry=%v err=%v stamp=%+v", retry, err, got.Stamp)
	}

	gotAgain, retryAgain, errAgain := op.Step(bg)
	if retryAgain || errAgain == nil || errAgain.Error() != err.Error() || !gotAgain.Stamp.IsZero() || *rounds != 1 {
		t.Fatalf("已終止的 ReadOp 再次呼叫應重播終止錯誤且不再重讀：retry=%v err=%v stamp=%+v rounds=%d", retryAgain, errAgain, gotAgain.Stamp, *rounds)
	}
}

func TestReadOpReturnsTrailingStampErrorOverUnverifiedReadError(t *testing.T) {
	t.Parallel()
	s, other := openStoreAndWriter(t, true)
	injectedReadErr := errors.New("unverified round query error")
	readFailed := 0
	rounds := onReadStepOnce(s, stepSettings, func() {
		if _, err := other.db.Execute(bg, "DROP TABLE ledger_meta"); err != nil {
			t.Errorf("移除 ledger_meta 失敗：%v", err)
		}
	})
	failQueries(s, func(sql string) error {
		if strings.Contains(sql, "FROM transactions") {
			readFailed++
			return injectedReadErr
		}
		return nil
	})

	op := s.StartMonthRead(view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
	got, retry, err := op.Step(bg)
	if readFailed != 1 {
		t.Fatalf("輪內查詢錯誤應實際發生 1 次，實際 %d 次", readFailed)
	}
	if retry || err == nil || errors.Is(err, injectedReadErr) || errors.Is(err, view.ErrVersionConflict) || !strings.Contains(err.Error(), "ledger_meta") || !got.Stamp.IsZero() {
		t.Fatalf("尾端標記查詢失敗時應優先回傳標記錯誤且不得重試：retry=%v err=%v stamp=%+v", retry, err, got.Stamp)
	}

	gotAgain, retryAgain, errAgain := op.Step(bg)
	if retryAgain || errAgain == nil || errAgain.Error() != err.Error() || !gotAgain.Stamp.IsZero() || *rounds != 1 {
		t.Fatalf("已終止的 ReadOp 再次呼叫應重播尾端標記錯誤且不再重讀：retry=%v err=%v stamp=%+v rounds=%d", retryAgain, errAgain, gotAgain.Stamp, *rounds)
	}
}

func TestCompletedReadOpIsolatesReturnedResults(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveTag{Tag: rules.Tag{ID: "t1", Name: "工作"}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "咖啡廳"}},
		rules.SaveBudget{Budget: rules.Budget{Total: 2000 * k, ByCategory: map[string]int64{"food": 1000 * k}}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID:            "rec-1",
			Kind:          rules.KindExpense,
			SubcategoryID: "lunch",
			AccountID:     "cash",
			Item:          "訂閱",
			Amount:        120 * k,
			Currency:      "TWD",
			TagIDs:        []string{"t1"},
			Freq:          rules.FreqWeekly,
			Interval:      1,
			Weekdays:      []int{1, 3},
			MonthDays:     []int{5},
			StartDate:     "2026-11-01",
			EndKind:       rules.EndNever,
		}},
		rules.NewTransaction{TxID: "tx-1", CreatedAt: at(1), Entry: rules.Expense{
			Date:             "2026-11-02",
			SubcategoryID:    "lunch",
			PaymentAccountID: "cash",
			MerchantID:       "m1",
			Item:             "拿鐵",
			Note:             "原始備註",
			Amount:           180 * k,
			Currency:         "TWD",
			TagIDs:           []string{"t1"},
		}},
		rules.NewTransaction{TxID: "tx-2", CreatedAt: at(2), Entry: rules.Expense{
			Date:             "2026-12-03",
			SubcategoryID:    "lunch",
			PaymentAccountID: "cash",
			MerchantID:       "m1",
			Item:             "便當",
			Note:             "次月備註",
			Amount:           240 * k,
			Currency:         "TWD",
			TagIDs:           []string{"t1"},
		}},
	)

	t.Run("month", func(t *testing.T) {
		op := s.StartMonthRead(view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
		first, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 1 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		first.Settings.PaymentAccounts[0].Name = "被改寫帳戶"
		first.Settings.RecurringRules[0].TagIDs[0] = "mut-tag"
		first.Settings.RecurringRules[0].Weekdays[0] = 99
		first.Settings.RecurringRules[0].MonthDays[0] = 99
		first.Settings.Budget.ByCategory["food"] = 1
		first.Home.Days[0].Transactions[0].TagNames[0] = "被改寫標籤"
		first.Home.Days[0].Transactions[0].Row.TagIDs[0] = "mut-tag"
		*first.Home.Days[0].Transactions[0].Row.Note = "被改寫備註"
		first.Budget.ByCategory[0].Name = "被改寫主類別"

		second, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 2 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		if second.Settings.PaymentAccounts[0].Name == "被改寫帳戶" ||
			second.Settings.RecurringRules[0].TagIDs[0] != "t1" ||
			second.Settings.RecurringRules[0].Weekdays[0] != 1 ||
			second.Settings.RecurringRules[0].MonthDays[0] != 5 ||
			second.Settings.Budget.ByCategory["food"] != 1000*k ||
			second.Home.Days[0].Transactions[0].TagNames[0] != "工作" ||
			second.Home.Days[0].Transactions[0].Row.TagIDs[0] != "t1" ||
			*second.Home.Days[0].Transactions[0].Row.Note != "原始備註" ||
			second.Budget.ByCategory[0].Name == "被改寫主類別" {
			t.Fatalf("改寫第 1 次 MonthResult 不得污染第 2 次結果：%+v", second)
		}
	})

	t.Run("search", func(t *testing.T) {
		op := s.StartSearchRead(view.SearchRequest{Query: "拿鐵", Limit: 10})
		first, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 1 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		first.Rows[0].TagNames[0] = "被改寫標籤"
		first.Rows[0].Row.TagIDs[0] = "mut-tag"
		*first.Rows[0].Row.Note = "被改寫備註"
		first.Settings.Budget.ByCategory["food"] = 1

		second, err := op.Run(bg)
		if err != nil {
			t.Fatalf("Run 重播應成功：err=%v", err)
		}
		if second.Rows[0].TagNames[0] != "工作" ||
			second.Rows[0].Row.TagIDs[0] != "t1" ||
			*second.Rows[0].Row.Note != "原始備註" ||
			second.Settings.Budget.ByCategory["food"] != 1000*k {
			t.Fatalf("改寫第 1 次 SearchResult 不得污染第 2 次結果：%+v", second)
		}
	})

	t.Run("account", func(t *testing.T) {
		op := s.StartAccountRead(view.AccountRequest{AccountID: "cash"})
		first, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 1 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		first.Detail.OpeningRow.Row.Item = "被改寫期初"
		first.Detail.MonthGroups[0].Transactions[0].TagNames[0] = "被改寫標籤"
		*first.Detail.MonthGroups[0].Transactions[0].Row.Note = "被改寫備註"

		second, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 2 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		if second.Detail.OpeningRow.Row.Item == "被改寫期初" ||
			second.Detail.MonthGroups[0].Transactions[0].TagNames[0] != "工作" ||
			*second.Detail.MonthGroups[0].Transactions[0].Row.Note == "被改寫備註" {
			t.Fatalf("改寫第 1 次 AccountResult 不得污染第 2 次結果：%+v", second)
		}
	})

	t.Run("stats", func(t *testing.T) {
		prev := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
		drill := view.StatsDrillFilter{
			Query:      view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-12"},
			CategoryID: "food",
		}
		op := s.StartStatsRead(view.StatsRequest{
			Query:       view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-12"},
			Prev:        &prev,
			Drill:       &drill,
			BudgetMonth: "2026-11",
			Today:       "2026-12-10",
		})
		first, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 1 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		first.Data.Categories[0].Subcategories[0].Name = "被改寫子類別"
		first.Data.Merchants[0].Name = "被改寫店家"
		*first.Data.PrevTotal = 1
		first.PrevData.Total = 1
		first.PrevData.Categories[0].Name = "被改寫上期"
		first.DrillRows[0].TagNames[0] = "被改寫標籤"
		first.ThisMonthBudget.ByCategory[0].Name = "被改寫本月預算"
		first.BudgetStatus.ByCategory[0].Name = "被改寫預算"
		first.BudgetSpent.Categories[0].Name = "被改寫已花"

		second, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 2 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		if second.Data.Categories[0].Subcategories[0].Name == "被改寫子類別" ||
			second.Data.Merchants[0].Name != "咖啡廳" ||
			second.Data.PrevTotal == nil || *second.Data.PrevTotal != 180*k ||
			second.PrevData.Total != 180*k ||
			second.PrevData.Categories[0].Name == "被改寫上期" ||
			second.DrillRows[0].TagNames[0] != "工作" ||
			second.ThisMonthBudget.ByCategory[0].Name == "被改寫本月預算" ||
			second.BudgetStatus.ByCategory[0].Name == "被改寫預算" ||
			second.BudgetSpent.Categories[0].Name == "被改寫已花" {
			t.Fatalf("改寫第 1 次 StatsResult 不得污染第 2 次結果：%+v", second)
		}

		balOp := s.StartStatsRead(view.StatsRequest{
			Query: view.StatsQuery{Tab: view.TabBalance, Period: view.PeriodSixMonth, Anchor: "2026-12"},
			Today: "2026-12-10",
		})
		bal1, retry, err := balOp.Step(bg)
		if retry || err != nil {
			t.Fatalf("收支統計第 1 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		origBucket := bal1.Data.BalanceLine[0].Bucket
		bal1.Data.BalanceLine[0].Bucket = "被改寫區間"
		bal2, retry, err := balOp.Step(bg)
		if retry || err != nil || bal2.Data.BalanceLine[0].Bucket != origBucket {
			t.Fatalf("改寫 BalanceLine 不得污染第 2 次結果：retry=%v err=%v bucket=%q want=%q", retry, err, bal2.Data.BalanceLine[0].Bucket, origBucket)
		}
	})

	t.Run("overview and concurrent callers", func(t *testing.T) {
		prev := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
		op := s.StartOverviewRead(view.OverviewRequest{
			Month:     "2026-11",
			Today:     "2026-11-10",
			Search:    &view.SearchRequest{Query: "拿鐵", Limit: 10},
			AccountID: "cash",
			Stats: &view.StatsRequest{
				Query:       view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-12"},
				Prev:        &prev,
				BudgetMonth: "2026-11",
				Today:       "2026-12-10",
			},
		})
		first, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 1 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		first.Settings.Budget.ByCategory["food"] = 1
		first.SubcategoryUses.Counts["lunch"] = 999
		first.MerchantTagUses.Merchants.Counts["m1"] = 999
		first.MerchantTagUses.Tags.Counts["t1"] = 999
		first.Accounts.CashAndBank[0].Account.Name = "被改寫帳戶"
		first.Search.Rows[0].TagNames[0] = "被改寫標籤"
		first.Account.OpeningRow.Row.Item = "被改寫期初"
		first.Stats.PrevData.Total = 1

		second, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 2 次 Step 應成功：retry=%v err=%v", retry, err)
		}
		if second.Settings.Budget.ByCategory["food"] != 1000*k ||
			second.SubcategoryUses.Counts["lunch"] != 2 ||
			second.MerchantTagUses.Merchants.Counts["m1"] != 2 ||
			second.MerchantTagUses.Tags.Counts["t1"] != 2 ||
			second.Accounts.CashAndBank[0].Account.Name == "被改寫帳戶" ||
			second.Search.Rows[0].TagNames[0] != "工作" ||
			second.Account.OpeningRow.Row.Item == "被改寫期初" ||
			second.Stats.PrevData.Total != 180*k {
			t.Fatalf("改寫第 1 次 OverviewResult 不得污染第 2 次結果：%+v", second)
		}

		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range 8 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				<-start
				res, stepRetry, stepErr := op.Step(bg)
				if stepRetry || stepErr != nil {
					t.Errorf("併發重播 Step 失敗：retry=%v err=%v", stepRetry, stepErr)
					return
				}
				if res.Settings.Budget.ByCategory["food"] != 1000*k || res.SubcategoryUses.Counts["lunch"] != 2 || res.Stats.PrevData.Total != 180*k {
					t.Errorf("併發重播讀到被污染的值：budget=%d uses=%d prev=%d", res.Settings.Budget.ByCategory["food"], res.SubcategoryUses.Counts["lunch"], res.Stats.PrevData.Total)
				}
				res.Settings.Budget.ByCategory["food"] = int64(id)
				res.SubcategoryUses.Counts["lunch"] = id + 100
				res.MerchantTagUses.Tags.Counts["t1"] = id + 100
				res.Search.Rows[0].TagNames[0] = fmt.Sprintf("mut-%d", id)
				res.Account.OpeningRow.Row.Item = fmt.Sprintf("mut-%d", id)
				res.Stats.PrevData.Total = int64(id)
			}(i)
		}
		close(start)
		wg.Wait()
	})
}

func TestReadPrefillAddsItemUsageOnlyForASubcategory(t *testing.T) {
	t.Parallel()
	s := filterStore(t)
	set, stamp, err := s.ReadSettings(bg)
	if err != nil {
		t.Fatal(err)
	}
	subs, err := s.SubcategoryUses(bg)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := s.MerchantTagUses(bg)
	if err != nil {
		t.Fatal(err)
	}
	usage, err := s.ItemUsage(bg, "lunch")
	if err != nil {
		t.Fatal(err)
	}
	if subs.Counts["lunch"] != 3 || shared.Merchants.Counts["dtf"] != 3 || shared.Tags.Counts["trip"] != 4 || len(usage.Items) != 1 {
		t.Fatalf("使用次數 %+v、%+v、%+v", subs, shared, usage)
	}
	want := view.PrefillResult{Stamp: stamp, Settings: set, SubcategoryUses: subs, MerchantTagUses: shared}
	if got, err := s.ReadPrefill(bg, ""); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("沒有子類別得到 %+v（%v），要 %+v", got, err, want)
	}
	want.ItemUsage = &usage
	if got, err := s.ReadPrefill(bg, "lunch"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("午餐得到 %+v（%v），要 %+v", got, err, want)
	}
	unused, err := s.ReadPrefill(bg, "snacks-unused")
	if err != nil || unused.ItemUsage == nil || len(unused.ItemUsage.Items) != 0 || unused.ItemUsage.LastPayment.Expense == nil {
		t.Errorf("沒用過的子類別得到 %+v（%v），要空的品項與上次付款", unused.ItemUsage, err)
	}
}

func TestReadPrefillAndBudgetReturnNothingWhenAnyQueryFails(t *testing.T) {
	t.Parallel()
	broken := errors.New("查詢失敗")
	for _, part := range []string{"FROM payment_accounts", "GROUP BY 1", "FROM tx_tags", "WITH used"} {
		s, _ := newStore(t)
		failQueries(s, func(sql string) error {
			if strings.Contains(sql, part) {
				return broken
			}
			return nil
		})
		if got, err := s.ReadPrefill(bg, "lunch"); !errors.Is(err, broken) || !reflect.DeepEqual(got, view.PrefillResult{}) {
			t.Errorf("%s 失敗時預填得到 %+v（%v）", part, got, err)
		}
	}
	s, _ := newStore(t)
	failQueries(s, func(sql string) error {
		if isSettingsBudgetQuery(sql) {
			return broken
		}
		return nil
	})
	if got, stamp, err := s.ReadBudgetStatus(bg, "2026-11", "2026-11-10"); !errors.Is(err, broken) || !stamp.IsZero() || got.Month != "" {
		t.Errorf("設定讀取失敗時預算得到 %+v、%+v（%v）", got, stamp, err)
	}
}
