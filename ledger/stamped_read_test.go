package ledger

import (
	"context"
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type stampedRead struct {
	name  string
	step  readStep
	read  func(context.Context, *Store) (int, view.ReadStamp, error)
	write func(*testing.T, *Store)
}

var stampedReads = []stampedRead{
	{name: "最近交易", step: stepRecent, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		txs, stamp, err := s.ReadRecentTransactions(ctx, "", NoLimit)
		return len(txs), stamp, err
	}},
	{name: "匯出交易", step: stepExport, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		rows, stamp, err := s.ReadExportTransactions(ctx)
		return len(rows), stamp, err
	}},
	{name: "設定", step: stepSettings, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		set, stamp, err := s.ReadSettings(ctx)
		return len(set.Tags), stamp, err
	}},
	{name: "單筆交易", step: stepTransaction, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		tx, stamp, err := s.ReadTransaction(ctx, rules.OpeningTxID("cash"))
		return hundreds(tx.Row.OrigAmount), stamp, err
	}, write: func(t *testing.T, s *Store) {
		mustCommit(t, s, at(1), rules.Rates{}, rules.EditTransaction{TxID: rules.OpeningTxID("cash"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1100 * k}})
	}},
	{name: "篩選交易", step: stepFiltered, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		txs, stamp, err := s.ReadFilteredTransactions(ctx, view.TxFilter{AccountID: "cash"})
		return len(txs), stamp, err
	}},
	{name: "付款帳戶", step: stepAccounts, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		accounts, stamp, err := s.ReadAccounts(ctx)
		if err != nil {
			return 0, stamp, err
		}
		return -hundreds(accounts.CashAndBank[0].Balance), stamp, nil
	}},
	{name: "月曆", step: stepCalendar, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		calendar, stamp, err := s.ReadCalendarMonth(ctx, "2026-11")
		return len(calendar.DayNet), stamp, err
	}},
	{name: "預算", step: stepBudget, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		budget, stamp, err := s.ReadBudgetStatus(ctx, "2026-11", "2026-11-10")
		return hundreds(budget.TotalSpent), stamp, err
	}},
	{name: "預算上限", step: stepBudget, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		budget, stamp, err := s.ReadBudgetStatus(ctx, "2026-11", "2026-11-10")
		return hundreds(budget.TotalLimit), stamp, err
	}, write: func(t *testing.T, s *Store) {
		mustCommit(t, s, at(1), rules.Rates{}, rules.SaveBudget{Budget: rules.Budget{Total: 100 * k}})
	}},
	{name: "定期交易", step: stepRecurring, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		list, stamp, err := s.ReadRecurring(ctx)
		return len(list), stamp, err
	}, write: func(t *testing.T, s *Store) {
		mustCommit(t, s, at(1), rules.Rates{}, monthly("netflix", "cash", "subscriptions", 300*k, "TWD", 1))
	}},
	{name: "記帳頁預填", step: stepPrefill, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		prefill, err := s.ReadPrefill(ctx, "lunch")
		return prefill.SubcategoryUses.Counts["lunch"], prefill.Stamp, err
	}},
	{name: "統計下鑽", step: stepStatsDrill, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		txs, stamp, err := s.ReadStatsDrill(ctx, view.StatsDrillFilter{Query: view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}})
		return len(txs), stamp, err
	}},
	{name: "盤點前帳上餘額", step: stepCountBook, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		book, stamp, err := s.ReadCountBookBalance(ctx, "cash", "2026-11-10", "")
		return -hundreds(book), stamp, err
	}},
	{name: "某日帳上餘額", step: stepAccountBalance, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		balance, stamp, err := s.ReadAccountBalanceAt(ctx, "cash", "2026-11-10", "")
		return -hundreds(balance), stamp, err
	}},
	{name: "待補算", step: stepPendingRates, read: func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		keys, stamp, err := s.ReadPendingRateKeys(ctx)
		return len(keys), stamp, err
	}, write: func(t *testing.T, s *Store) {
		offline := rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-02"}}}
		mustCommit(t, s, at(1), offline, rules.NewTransaction{TxID: "ramen", CreatedAt: at(1), Entry: rules.Expense{Date: "2026-11-02", SubcategoryID: "dinner", PaymentAccountID: "cash-jpy", Amount: 1000 * k, Currency: "JPY"}})
	}},
}

func hundreds(amount int64) int { return int(amount / (100 * k)) }

func spendWithNewTag(id string, minute int) []rules.Change {
	return []rules.Change{
		rules.SaveTag{Tag: rules.Tag{ID: "tag-" + id, Name: "標籤" + id}},
		spend(id, "2026-11-02", "cash", 100*k, at(minute)),
	}
}

func TestStampedReadsReturnTheVersionTheirDataCameFrom(t *testing.T) {
	t.Parallel()
	for _, tc := range stampedReads {
		t.Run(tc.name, func(t *testing.T) {
			runForEachWriter(t, func(t *testing.T, s, writer *Store) {
				before, first, err := tc.read(bg, s)
				if err != nil {
					t.Fatal(err)
				}
				onReadStepOnce(s, tc.step, func() {
					if tc.write != nil {
						tc.write(t, writer)
						return
					}
					mustCommit(t, writer, at(1), rules.Rates{}, spendWithNewTag("a", 1)...)
				})
				after, stamp, err := tc.read(bg, s)
				if err != nil {
					t.Fatal(err)
				}
				if after != before+1 || stamp.Version != first.Version+1 || !stamp.SameStore(first) {
					t.Errorf("讀取期間寫入後得到 %d 筆、標記 %+v，要 %d 筆、v%d", after, stamp, before+1, first.Version+1)
				}
			})
		})
	}
}

func TestStampedReadsStopWhenTheLedgerKeepsChanging(t *testing.T) {
	t.Parallel()
	for _, tc := range stampedReads {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newStore(t)
			hits := 0
			onReadStep(s, tc.step, 0, func(hit int) {
				hits = hit
				mustCommit(t, s, at(hit), rules.Rates{}, spend(string(rune('a'+hit)), "2026-11-02", "cash", 100*k, at(hit)))
			})
			n, stamp, err := tc.read(bg, s)
			if !errors.Is(err, view.ErrVersionConflict) || hits != MaxReadAttempts || n != 0 || !stamp.IsZero() {
				t.Errorf("得到 %d 筆、%+v（%v），讀了 %d 輪；要 ErrVersionConflict 與 %d 輪", n, stamp, err, hits, MaxReadAttempts)
			}
		})
	}
}

func TestReadTransactionFindsOneWrittenWhileItWasReading(t *testing.T) {
	t.Parallel()
	runForEachWriter(t, func(t *testing.T, s, writer *Store) {
		onReadStepOnce(s, stepTransaction, func() { mustCommit(t, writer, at(1), rules.Rates{}, spend("late", "2026-11-02", "cash", 100*k, at(1))) })
		tx, stamp, err := s.ReadTransaction(bg, "late")
		if err != nil || tx.Row.ID != "late" || stamp.Version != 2 {
			t.Errorf("得到 %+v、%+v（%v），要 v2 的 late", tx.Row, stamp, err)
		}
	})
}

func TestReadTransactionDropsOneDeletedWhileItWasReading(t *testing.T) {
	t.Parallel()
	runForEachWriter(t, func(t *testing.T, s, writer *Store) {
		mustCommit(t, writer, at(1), rules.Rates{}, spend("brief", "2026-11-02", "cash", 100*k, at(1)))
		onReadStepOnce(s, stepTransaction, func() { mustCommit(t, writer, at(2), rules.Rates{}, rules.DeleteTransaction{TxID: "brief"}) })
		if tx, _, err := s.ReadTransaction(bg, "brief"); !errors.Is(err, view.ErrNotFound) {
			t.Errorf("得到 %+v（%v），要 ErrNotFound", tx.Row, err)
		}
	})
}
