package ledger

import (
	"context"
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type stampedRead struct {
	name string
	step readStep
	read func(context.Context, *Store) (int, view.ReadStamp, error)
}

var stampedReads = []stampedRead{
	{"最近交易", stepRecent, func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		txs, stamp, err := s.ReadRecentTransactions(ctx, "", NoLimit)
		return len(txs), stamp, err
	}},
	{"匯出交易", stepExport, func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		rows, stamp, err := s.ReadExportTransactions(ctx)
		return len(rows), stamp, err
	}},
	{"設定", stepSettings, func(ctx context.Context, s *Store) (int, view.ReadStamp, error) {
		set, stamp, err := s.ReadSettings(ctx)
		return len(set.Tags), stamp, err
	}},
}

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
				onReadStepOnce(s, tc.step, func() { mustCommit(t, writer, at(1), rules.Rates{}, spendWithNewTag("a", 1)...) })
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
