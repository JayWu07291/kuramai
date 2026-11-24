package syncer_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

func previewOf(t *testing.T, s *syncer.Sync, e rules.Entry) syncer.Preview {
	t.Helper()
	settings, err := s.ReadSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p, err := syncer.NewPreview(settings, submission(t, e))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAPreviewPutsTheTransactionInItsMonthBeforeItIsSent(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	before := readMonth(t, s, november)
	m := previewOf(t, s, bankExpense()).Month(before, november)
	if len(m.Transactions) != 2 || summaryOf(m, "lunch") != 430_000 {
		t.Errorf("預覽的 11 月 %+v", m)
	}
	if len(before.Transactions) != 1 || summaryOf(before, "lunch") != 180_000 {
		t.Errorf("預覽改了原本的內容 %+v", before)
	}
	if n := len(f.takeCommits()); n != 0 {
		t.Errorf("預覽送出了 %d 次", n)
	}
}

func TestAPreviewOfACashTransactionReadsNothing(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	settings, err := s.ReadSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.takePaths()
	if _, err := syncer.NewPreview(settings, submission(t, cashExpense("2026-11-10", 30_000))); err != nil {
		t.Fatal(err)
	}
	if paths := f.takePaths(); len(paths) != 0 {
		t.Errorf("讀取 %v", paths)
	}
}

func TestAPreviewLeavesAMonthThatAlreadyHasTheTransaction(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	readMonth(t, s, november)
	p := previewOf(t, s, bankExpense())
	send(t, s, bankExpense())
	m := p.Month(cachedMonth(t, s, november), november)
	if len(m.Transactions) != 2 || summaryOf(m, "lunch") != 430_000 {
		t.Errorf("算了 2 次：%+v", m)
	}
}

func TestAPreviewLeavesAnotherMonth(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	october := bankExpense()
	october.Date = "2026-10-31"
	m := previewOf(t, s, october).Month(readMonth(t, s, november), november)
	if len(m.Transactions) != 1 || summaryOf(m, "lunch") != 180_000 {
		t.Errorf("11 月變成 %+v", m)
	}
}

func TestAPreviewMovesTheBalances(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	before := readAccounts(t, s)
	after := previewOf(t, s, bankExpense()).Accounts(before)
	balance := func(a syncer.Accounts) int64 {
		i := slices.IndexFunc(a.Balances, func(b syncer.AccountBalance) bool { return b.PaymentAccountID == "esun" })
		return a.Balances[i].Amount
	}
	if balance(after) != -14_750_000 || balance(before) != -14_500_000 {
		t.Errorf("玉山的餘額 %d，原本的內容 %d", balance(after), balance(before))
	}
}

func TestAPreviewReturnsTheInputErrorBeforeSending(t *testing.T) {
	f := newFakeAPI(t)
	s := newSync(t, f, t.TempDir())
	settings, err := s.ReadSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	e := bankExpense()
	e.SubcategoryID = ""
	_, err = syncer.NewPreview(settings, submission(t, e))
	var input *rules.InputError
	if !errors.As(err, &input) || input.Code != rules.CodeInvalidSubcategory {
		t.Errorf("錯誤 %v", err)
	}
}
