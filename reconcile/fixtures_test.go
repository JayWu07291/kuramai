package reconcile

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

var (
	bank      = rules.PaymentAccount{ID: "bank", Name: "範例銀行", Kind: rules.AccountBank, Currency: rules.HomeCurrency}
	cash      = rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: rules.HomeCurrency}
	invest    = rules.PaymentAccount{ID: "invest", Name: "範例投資", Kind: rules.AccountInvestment, Currency: rules.HomeCurrency, SettlementAccountID: "bank"}
	yen       = rules.PaymentAccount{ID: "yen", Name: "範例日圓", Kind: rules.AccountBank, Currency: "JPY"}
	testNow   = time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	realNames = []string{"王大明", "王○明", "王*明", "陳○華", "陳小華", "林範例"}
	nicknames = NicknameConfig{
		SelfNames:      []string{"林範例", "林○例"},
		Counterparties: []NicknameRule{{Nickname: "室友", Patterns: []string{"王○明"}}, {Nickname: "同事甲", Patterns: []string{"陳○華", "陳小華"}}},
	}
)

func spend(id, date string, amount int64) rules.TransactionRow {
	method, subcategory := rules.MethodCard, "lunch"
	return rules.TransactionRow{
		ID: id, Kind: rules.KindExpense, Date: date, Item: "午餐", SubcategoryID: &subcategory, AccountID: bank.ID, PaymentMethod: &method,
		OrigCurrency: rules.HomeCurrency, OrigAmount: amount, AccountDelta: -amount, SubcatAmount: amount,
		CreatedAt: date + "T04:00:00Z", UpdatedAt: date + "T04:00:00Z",
	}
}

func estimate(id, date string, yen, home int64) rules.TransactionRow {
	row := spend(id, date, home)
	row.OrigCurrency, row.OrigAmount, row.IsEstimate = "JPY", yen, true
	return row
}

func opening(amount int64) rules.TransactionRow {
	return rules.TransactionRow{
		ID: rules.OpeningTxID(bank.ID), Kind: rules.KindOpeningBalance, Date: "2026-11-01", AccountID: bank.ID,
		OrigCurrency: rules.HomeCurrency, OrigAmount: amount, AccountDelta: amount, CreatedAt: "2026-11-01T00:00:00Z", UpdatedAt: "2026-11-01T00:00:00Z",
	}
}

func ledgerOf(version int64, rows ...rules.TransactionRow) LedgerState {
	return LedgerState{Version: version, Account: bank, Accounts: map[string]rules.PaymentAccount{bank.ID: bank, cash.ID: cash, invest.ID: invest, yen.ID: yen}, Rows: rows}
}

func line(date, description string, amount int64) StatementLine {
	return StatementLine{Date: date, Description: description, AmountMilli: amount}
}

func openTestStore(t testing.TB) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := OpenStore(dir, EnvTest)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func start(t testing.TB, s *Store, l LedgerState, lines ...StatementLine) Session {
	t.Helper()
	got, err := s.StartSession(StartInput{Statement: Statement{Lines: lines}, Ledger: l, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func decide(s *Store, l LedgerState, id string, in ResolutionInput) (Session, error) {
	current, err := s.Session(l.Account.ID)
	if err != nil {
		return Session{}, err
	}
	in.ExpectedSessionID, in.ExpectedRevisionID = current.SessionID, current.RevisionID
	return s.ResolveItem(l, id, in)
}

func commit(s *Store) error {
	written, err := s.Session(bank.ID)
	if err != nil {
		return err
	}
	return s.CommitSession(written, testNow)
}

func filesUnder(t testing.TB, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func storedFiles(t testing.TB, dir string) map[string]string {
	t.Helper()
	out := filesUnder(t, dir)
	maps.DeleteFunc(out, func(name, _ string) bool { return strings.HasSuffix(name, ".lock") })
	return out
}

func checkNoRealNames(t testing.TB, dir string) {
	t.Helper()
	for name, content := range filesUnder(t, dir) {
		if strings.HasSuffix(name, "/"+nicknamesFile) {
			continue
		}
		for _, real := range realNames {
			if strings.Contains(content, real) {
				t.Errorf("%s 含有真實姓名 %s", name, real)
			}
		}
	}
}

func statuses(s Session) []ItemStatus {
	out := make([]ItemStatus, len(s.Items))
	for i, it := range s.Items {
		out[i] = it.Status
	}
	return out
}

func keepEntry(e rules.Entry, _ int64) (rules.Entry, error) { return e, nil }
