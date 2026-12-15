package ledger

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (s *Store) GenerateDueRecurring(ctx context.Context, today string, now time.Time) (int, error) {
	return s.GenerateDueRecurringWithID(ctx, today, now, newID)
}

func (s *Store) GenerateDueRecurringWithID(ctx context.Context, today string, now time.Time, idFunc func() string) (int, error) {
	if idFunc == nil {
		idFunc = newID
	}
	var changes []rules.Change
	err := s.reading(func(q querier) error {
		list, err := loadRecurringRules(ctx, q)
		if err != nil {
			return err
		}
		rows, err := q.Query(ctx, "SELECT recurring_id, scheduled_date FROM transactions WHERE recurring_id IS NOT NULL")
		if err != nil {
			return err
		}
		existing := map[string]map[string]bool{}
		for _, v := range rows.Values {
			id := text(v[0])
			if existing[id] == nil {
				existing[id] = map[string]bool{}
			}
			existing[id][text(v[1])] = true
		}
		for _, r := range list {
			for _, date := range rules.DueScheduledDates(r, today, existing[r.ID]) {
				e, err := r.EntryOn(date)
				if err != nil {
					return err
				}
				changes = append(changes, rules.NewTransaction{TxID: idFunc(), Entry: e, CreatedAt: now, RecurringID: r.ID, ScheduledDate: date})
			}
		}
		return nil
	})
	if err != nil || len(changes) == 0 {
		return 0, err
	}
	var offline rules.Rates
	for {
		_, err := s.Commit(ctx, changes, now, offline)
		var missing *rules.MissingError
		if !errors.As(err, &missing) || len(offline.Unavailable) > 0 {
			if err != nil {
				return 0, err
			}
			return len(changes), nil
		}
		for _, item := range missing.Items {
			if item.Required || item.Kind != rules.MissingMarketRate {
				return 0, err
			}
			offline.Unavailable = append(offline.Unavailable, rules.RateDay{Currency: item.ID, Date: item.Date})
		}
	}
}

func (s *Store) PendingRateKeys(ctx context.Context) (map[view.PendingRateKey][]string, error) {
	out := map[view.PendingRateKey][]string{}
	err := s.reading(func(q querier) error {
		rows, err := q.Query(ctx, `SELECT date, CASE WHEN orig_currency != ? THEN orig_currency ELSE to_orig_currency END, id
FROM transactions WHERE deleted_at IS NULL AND pending_fill = 1 ORDER BY date, created_at, id`, rules.HomeCurrency)
		if err != nil {
			return err
		}
		for _, v := range rows.Values {
			key := view.PendingRateKey{Date: text(v[0]), Currency: text(v[1])}
			out[key] = append(out[key], text(v[2]))
		}
		return nil
	})
	return out, err
}

type RateFetcher interface {
	MarketRate(ctx context.Context, currency, date string) (rules.Rate, error)
}

func FillPendingRates(ctx context.Context, store *Store, fetcher RateFetcher, now time.Time) (int, error) {
	pending, err := store.PendingRateKeys(ctx)
	if err != nil {
		return 0, err
	}
	keys := slices.SortedFunc(maps.Keys(pending), func(a, b view.PendingRateKey) int {
		return cmp.Or(strings.Compare(a.Date, b.Date), strings.Compare(a.Currency, b.Currency))
	})
	rates := rules.Rates{Market: map[string]map[string]rules.Rate{}}
	var changes []rules.Change
	for _, key := range keys {
		rate, err := fetcher.MarketRate(ctx, key.Currency, key.Date)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return 0, ctxErr
		}
		if err != nil {
			continue
		}
		if rates.Market[key.Currency] == nil {
			rates.Market[key.Currency] = map[string]rules.Rate{}
		}
		rates.Market[key.Currency][key.Date] = rate
		for _, id := range pending[key] {
			changes = append(changes, rules.FillEstimate{TxID: id})
		}
	}
	if len(changes) == 0 {
		return 0, nil
	}
	res, err := store.Commit(ctx, changes, now, rates)
	if err != nil {
		return 0, err
	}
	filled := 0
	for _, c := range changes {
		if slices.Contains(res.TxIDs, c.(rules.FillEstimate).TxID) {
			filled++
		}
	}
	return filled, nil
}
