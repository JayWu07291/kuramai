package ledger

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const k = rules.AmountScale

var (
	t0      = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	cash    = rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD"}
	esun    = rules.PaymentAccount{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD"}
	cashJPY = rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Kind: rules.AccountCash, Currency: "JPY"}
	broker  = rules.PaymentAccount{ID: "broker", Name: "證券", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "esun"}
)

func at(minutes int) time.Time { return t0.Add(time.Duration(minutes) * time.Minute) }

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	defaults := rules.DefaultSettings()
	s := openAt(t, path, OpenOptions{Defaults: &defaults})
	var changes []rules.Change
	for _, a := range []rules.PaymentAccount{cash, esun, cashJPY, broker} {
		changes = append(changes, rules.SavePaymentAccount{Account: a})
	}
	for _, a := range []rules.PaymentAccount{cash, esun, cashJPY, broker} {
		changes = append(changes, rules.NewTransaction{TxID: rules.OpeningTxID(a.ID), CreatedAt: t0, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: a.ID, Amount: 1000 * k}})
	}
	mustCommit(t, s, at(0), rules.Rates{}, changes...)
	return s, path
}

func mustCommit(t *testing.T, s *Store, now time.Time, rates rules.Rates, changes ...rules.Change) view.CommitResult {
	t.Helper()
	r, err := s.Commit(bg, changes, now, rates)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func spend(id, date, account string, amount int64, created time.Time) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: created, Entry: rules.Expense{
		Date: date, SubcategoryID: "lunch", PaymentAccountID: account, Amount: amount, Currency: "TWD",
	}}
}

func count(id, date, account string, actual int64, created time.Time) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: created, Entry: rules.CashCount{Date: date, PaymentAccountID: account, ActualAmount: actual}}
}

func txOf(t *testing.T, s *Store, id string) rules.TransactionRow {
	t.Helper()
	rows, err := loadTxs(bg, s.db, "id = ?", id)
	if err != nil || len(rows) != 1 {
		t.Fatalf("讀取交易 %s：%v（%d 筆）", id, err, len(rows))
	}
	return rows[0]
}

func TestEachCommitBumpsTheLedgerVersionOnce(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	r := mustCommit(t, s, at(1), rules.Rates{}, spend("a", "2026-11-02", "cash", 100*k, at(1)), spend("b", "2026-11-02", "cash", 50*k, at(1)))
	if r.LedgerVersion != 2 || !reflect.DeepEqual(r.TxIDs, []string{"a", "b"}) {
		t.Errorf("提交結果 %+v，要版本 2 和交易 a、b", r)
	}
	if v, _ := s.LedgerVersion(bg); v != 2 {
		t.Errorf("ledger_version 是 %d，要 2", v)
	}
	if n, _ := s.LiveTxCount(bg); n != 6 {
		t.Errorf("存活交易 %d 筆，要 6 筆", n)
	}
}

func TestARefusedCommitWritesNothing(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	_, err := s.Commit(bg, []rules.Change{spend("a", "2026-10-31", "cash", 100*k, at(1))}, at(1), rules.Rates{})
	var input *rules.InputError
	if !errors.As(err, &input) || input.Code != rules.CodeBeforeOpeningDate {
		t.Fatalf("早於開帳日的支出得到 %v，要 CodeBeforeOpeningDate", err)
	}
	if v, _ := s.LedgerVersion(bg); v != 1 {
		t.Errorf("ledger_version 是 %d，要維持 1", v)
	}
}

func TestACommitThatLosesTheRaceIsRecomputedAndRetried(t *testing.T) {
	t.Parallel()
	s, path := newStore(t)
	other := openAt(t, path, OpenOptions{})
	calls := 0
	s.beforeWrite = func() {
		calls++
		if calls == 1 {
			mustCommit(t, other, at(2), rules.Rates{}, spend("theirs", "2026-11-03", "cash", 300*k, at(2)))
		}
	}
	mustCommit(t, s, at(3), rules.Rates{}, count("mine", "2026-11-05", "cash", 600*k, at(3)))
	if calls != 2 {
		t.Errorf("寫入嘗試 %d 次，要 2 次", calls)
	}
	if v, _ := s.LedgerVersion(bg); v != 3 {
		t.Errorf("ledger_version 是 %d，要 3", v)
	}
	if got := txOf(t, s, "mine").OrigAmount; got != 100*k {
		t.Errorf("重算後盤點差額是 %d，要 %d（帳上 700、實際 600）", got, 100*k)
	}
}

func TestACommitGivesUpAfterThreeRetries(t *testing.T) {
	t.Parallel()
	s, path := newStore(t)
	other := openAt(t, path, OpenOptions{})
	calls := 0
	s.beforeWrite = func() {
		calls++
		mustCommit(t, other, at(2), rules.Rates{}, spend("theirs-"+string(rune('a'+calls)), "2026-11-03", "cash", k, at(2)))
	}
	_, err := s.Commit(bg, []rules.Change{spend("mine", "2026-11-04", "cash", k, at(3))}, at(3), rules.Rates{})
	if !errors.Is(err, errVersionMismatch) {
		t.Fatalf("一直衝突得到 %v，要版本衝突錯誤", err)
	}
	if calls != 4 {
		t.Errorf("寫入嘗試 %d 次，要 1 次加重試 3 次", calls)
	}
}

func TestEditingBeforeSameDayCashCountsRecountsThemInCreationOrder(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{}, spend("lunch", "2026-11-05", "cash", 100*k, at(1)))
	mustCommit(t, s, at(2), rules.Rates{}, count("first", "2026-11-10", "cash", 850*k, at(2)))
	mustCommit(t, s, at(3), rules.Rates{}, count("second", "2026-11-10", "cash", 800*k, at(3)))
	mustCommit(t, s, at(4), rules.Rates{}, spend("late", "2026-11-10", "cash", 10*k, at(4)))
	edit := rules.EditTransaction{TxID: "lunch", Entry: rules.Expense{Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash", Amount: 200 * k, Currency: "TWD"}}
	mustCommit(t, s, at(5), rules.Rates{}, edit)
	if got := txOf(t, s, "first").OrigAmount; got != -60*k {
		t.Errorf("第 1 筆盤點差額 %d，要 %d（帳上 790、實際 850）", got, -60*k)
	}
	if got := txOf(t, s, "second").OrigAmount; got != 50*k {
		t.Errorf("第 2 筆盤點差額 %d，要 %d（帳上 850、實際 800）", got, 50*k)
	}
}

func TestNeededCashCountRatesListsLaterForeignCountsWithoutARate(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	offline := rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-10"}}}
	mustCommit(t, s, at(1), offline, count("jpy-count", "2026-11-10", "cash-jpy", 900*k, at(1)))
	pay := rules.NewTransaction{TxID: "pay", CreatedAt: at(2), Entry: rules.Expense{Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 50 * k, Currency: "JPY"}}
	got, err := s.NeededCashCountRates(bg, []rules.Change{pay})
	if err != nil {
		t.Fatal(err)
	}
	if want := []view.PendingRateKey{{Date: "2026-11-10", Currency: "JPY"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("缺率清單 %v，要 %v", got, want)
	}
	got, err = s.NeededCashCountRates(bg, []rules.Change{spend("twd", "2026-11-05", "cash", k, at(2))})
	if err != nil || len(got) != 0 {
		t.Errorf("只動台幣帳戶的缺率清單 %v（%v），要空的", got, err)
	}
	rates := rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-05": 0.21, "2026-11-10": 0.2}}}
	mustCommit(t, s, at(2), rates, pay)
	if r := txOf(t, s, "jpy-count"); r.MarketRate == nil || r.OrigAmount != 50*k || r.SubcatAmount != 10*k {
		t.Errorf("補上匯率後的盤點 %+v，要差額 50 日圓、台幣 10", r)
	}
}

func TestACommitSequenceWritesEveryBatchUnderOneVersion(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	post := rules.PaymentAccount{ID: "post", Name: "郵局", Kind: rules.AccountBank, Currency: "TWD"}
	first := []rules.Change{
		rules.SavePaymentAccount{Account: post},
		rules.NewTransaction{TxID: rules.OpeningTxID("post"), CreatedAt: at(1), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "post", Amount: 500 * k}},
		spend("old", "2026-11-02", "post", 100*k, at(1)),
		count("old-count", "2026-11-03", "post", 350*k, at(1)),
	}
	archived := post
	archived.Archived = true
	r, err := s.CommitSequence(bg, [][]rules.Change{first, {rules.SavePaymentAccount{Account: archived, AllowArchiveLast: true}}}, at(1), rules.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	if r.LedgerVersion != 2 {
		t.Errorf("版本 %d，要 2", r.LedgerVersion)
	}
	set, _ := s.Settings(bg)
	if a := set.PaymentAccounts[len(set.PaymentAccounts)-1]; a.ID != "post" || !a.Archived {
		t.Errorf("最後一個帳戶是 %+v，要已封存的郵局", a)
	}
	if got := txOf(t, s, "old-count").OrigAmount; got != 50*k {
		t.Errorf("盤點差額 %d，要 %d", got, 50*k)
	}
}

func TestAFailingBatchRollsBackTheWholeSequence(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	post := rules.PaymentAccount{ID: "post", Name: "郵局", Kind: rules.AccountBank, Currency: "TWD"}
	dup := rules.PaymentAccount{ID: "post2", Name: "郵局", Kind: rules.AccountBank, Currency: "TWD"}
	_, err := s.CommitSequence(bg, [][]rules.Change{{rules.SavePaymentAccount{Account: post}}, {rules.SavePaymentAccount{Account: dup}}}, at(1), rules.Rates{})
	if err == nil {
		t.Fatal("第 2 段重名卻沒有錯誤")
	}
	set, _ := s.Settings(bg)
	if len(set.PaymentAccounts) != 4 {
		t.Errorf("失敗後有 %d 個帳戶，要維持 4 個", len(set.PaymentAccounts))
	}
	if v, _ := s.LedgerVersion(bg); v != 1 {
		t.Errorf("ledger_version 是 %d，要維持 1", v)
	}
}

func TestANewCashCountCreatedEarlierStopsBeforeLaterSameDayCounts(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(5), rules.Rates{}, count("later", "2026-11-10", "cash", 700*k, at(5)))
	mustCommit(t, s, at(6), rules.Rates{}, count("earlier", "2026-11-10", "cash", 900*k, at(3)))
	if got := txOf(t, s, "earlier").OrigAmount; got != 100*k {
		t.Errorf("較早建立的盤點差額 %d，要 %d（帳上 1000、實際 900）", got, 100*k)
	}
	if got := txOf(t, s, "later").OrigAmount; got != 200*k {
		t.Errorf("較晚建立的盤點差額 %d，要 %d（帳上 900、實際 700）", got, 200*k)
	}
}

func TestAMissingLedgerVersionRowFailsClosed(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	if _, err := s.db.Execute(bg, "DELETE FROM ledger_meta"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(bg, []rules.Change{spend("a", "2026-11-02", "cash", k, at(1))}, at(1), rules.Rates{}); err == nil {
		t.Fatal("沒有 ledger_meta 時寫入沒有錯誤")
	}
	if n, _ := s.LiveTxCount(bg); n != 4 {
		t.Errorf("寫入失敗後有 %d 筆交易，要維持 4 筆", n)
	}
}

func TestAnExistingTransactionIDCannotBeInsertedAgain(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{}, spend("a", "2026-11-02", "cash", k, at(1)))
	if _, err := s.Commit(bg, []rules.Change{spend("a", "2026-11-03", "cash", 2*k, at(2))}, at(2), rules.Rates{}); err == nil {
		t.Fatal("重複的交易 ID 沒有錯誤")
	}
	if v, _ := s.LedgerVersion(bg); v != 2 {
		t.Errorf("ledger_version 是 %d，要維持 2", v)
	}
	if got := txOf(t, s, "a").Date; got != "2026-11-02" {
		t.Errorf("交易 a 的日期變成 %s", got)
	}
}

func TestTwoNewSameDayCashCountsInOneCommitEachStopAtTheirOwnPlace(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(5), rules.Rates{}, count("middle", "2026-11-10", "cash", 800*k, at(5)))
	mustCommit(t, s, at(8), rules.Rates{}, count("first", "2026-11-10", "cash", 900*k, at(3)), count("last", "2026-11-10", "cash", 600*k, at(7)))
	want := map[string]int64{"first": 100 * k, "middle": 100 * k, "last": 200 * k}
	for id, d := range want {
		if got := txOf(t, s, id).OrigAmount; got != d {
			t.Errorf("盤點 %s 差額 %d，要 %d", id, got, d)
		}
	}
}

func TestCommitAtVersionRejectsStaleOrConcurrentVersionChange(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	v0, err := s.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	mustCommit(t, s, at(1), rules.Rates{}, spend("a", "2026-11-02", "cash", k, at(1)))
	if _, err := s.CommitAtVersion(bg, []rules.Change{spend("b", "2026-11-03", "cash", k, at(2))}, at(2), rules.Rates{}, v0); !errors.Is(err, view.ErrVersionConflict) {
		t.Fatalf("過期版本 CommitAtVersion 得到 %v，要 ErrVersionConflict", err)
	}
	v1, err := s.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	raced := false
	s.beforeWrite = func() {
		if raced {
			return
		}
		raced = true
		mustCommit(t, s, at(3), rules.Rates{}, spend("other", "2026-11-03", "cash", k, at(3)))
	}
	if _, err := s.CommitAtVersion(bg, []rules.Change{spend("c", "2026-11-03", "cash", k, at(4))}, at(4), rules.Rates{}, v1); !errors.Is(err, view.ErrVersionConflict) {
		t.Fatalf("併發變更時 CommitAtVersion 得到 %v，要 ErrVersionConflict", err)
	}
	s.beforeWrite = nil
	v2, _ := s.LedgerVersion(bg)
	if _, err := s.CommitAtVersion(bg, []rules.Change{spend("c", "2026-11-03", "cash", k, at(5))}, at(5), rules.Rates{}, v2); err != nil {
		t.Fatalf("符合版本 CommitAtVersion 失敗：%v", err)
	}
}
