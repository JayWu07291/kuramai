package seed

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
)

const Months = 6

const pendingDays = 3

var (
	cash    = rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet", SortOrder: 1}
	bank    = rules.PaymentAccount{ID: "bank", Name: "薪轉帳戶", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark", SortOrder: 2}
	digital = rules.PaymentAccount{ID: "digital", Name: "數位帳戶", Kind: rules.AccountBank, Currency: "TWD", Icon: "smartphone", SortOrder: 3}
	icCard  = rules.PaymentAccount{ID: "ic-card", Name: "悠遊卡", Kind: rules.AccountICCard, Currency: "TWD", Icon: "train-front", SortOrder: 4}
	broker  = rules.PaymentAccount{ID: "broker", Name: "投資帳戶", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "bank", Icon: "trending-up", SortOrder: 5}
	jpyBank = rules.PaymentAccount{ID: "bank-jpy", Name: "日圓活存", Kind: rules.AccountBank, Currency: "JPY", Icon: "landmark", SortOrder: 6}
	jpyCash = rules.PaymentAccount{ID: "cash-jpy", Name: "日圓現金", Kind: rules.AccountCash, Currency: "JPY", Icon: "wallet", SortOrder: 7}
	tripTag = rules.Tag{ID: "trip", Name: "旅行"}
)

const archivedCategory = "learning"

const milli = rules.AmountScale

type Summary struct {
	Commits       int
	Transactions  int
	LedgerVersion int64
}

type generator struct {
	rng       *rand.Rand
	merchants map[string]string
}

var weekStarts = []int{1, 8, 15, 22}

func Populate(ctx context.Context, store *ledger.Store, today time.Time) (Summary, error) {
	g := &generator{rng: rand.New(rand.NewPCG(168, 168)), merchants: map[string]string{}}
	first := time.Date(today.Year(), today.Month()-Months+1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	defaults := DefaultSettings()
	s := &writer{
		ctx:   ctx,
		store: store,
		g:     g,
		rates: marketRates(first, last.AddDate(0, 0, -pendingDays)),
	}
	at := func(d time.Time) time.Time {
		if !d.Before(last) {
			return today
		}
		return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, today.Location())
	}

	var changes []rules.Change
	for _, a := range []rules.PaymentAccount{cash, bank, digital, icCard, broker, jpyBank, jpyCash} {
		changes = append(changes, rules.SavePaymentAccount{Account: a})
	}
	changes = append(changes, rules.SaveTag{Tag: tripTag})
	for _, name := range merchantNames {
		id := g.uuid()
		g.merchants[name] = id
		changes = append(changes, rules.SaveMerchant{Merchant: rules.Merchant{ID: id, Name: name}})
	}
	opening := first.Format(time.DateOnly)
	for _, o := range []rules.OpeningBalance{
		{Date: opening, PaymentAccountID: cash.ID, Amount: 3000 * milli},
		{Date: opening, PaymentAccountID: bank.ID, Amount: 85000 * milli},
		{Date: opening, PaymentAccountID: digital.ID, Amount: 12000 * milli},
		{Date: opening, PaymentAccountID: icCard.ID, Amount: 500 * milli},
		{Date: opening, PaymentAccountID: broker.ID, Amount: 100000 * milli},
		{Date: opening, PaymentAccountID: jpyBank.ID, Amount: 20000 * milli},
		{Date: opening, PaymentAccountID: jpyCash.ID, Amount: 0},
	} {
		changes = append(changes, rules.NewTransaction{TxID: rules.OpeningTxID(o.PaymentAccountID), Entry: o})
	}
	changes = append(changes,
		rules.SaveBudget{Budget: rules.Budget{
			Total: 45000 * milli,
			ByCategory: map[string]int64{
				"food":          12000 * milli,
				"shopping":      8000 * milli,
				"transport":     4000 * milli,
				"entertainment": 5000 * milli,
			},
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-streaming", Kind: rules.KindExpense, SubcategoryID: "subscriptions",
			AccountID: digital.ID, PaymentMethod: rules.MethodCard, MerchantID: g.merchants["影音串流"],
			Item: "影音串流月費", Amount: 390 * milli, Currency: rules.HomeCurrency,
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{3}, StartDate: opening, EndKind: rules.EndNever,
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-digital-transfer", Kind: rules.KindTransfer,
			AccountID: bank.ID, ToAccountID: digital.ID,
			Item: "定期轉入數位帳戶", Amount: 8000 * milli, Currency: rules.HomeCurrency,
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5}, StartDate: opening, EndKind: rules.EndNever,
		}},
	)
	if err := s.send(changes, at(first)); err != nil {
		return Summary{}, err
	}

	var entries []dated
	for month := range Months {
		start := first.AddDate(0, month, 0)
		entries = append(entries, g.monthly(start, month)...)
		for d := start; d.Month() == start.Month() && !d.After(last); d = d.AddDate(0, 0, 1) {
			if month == tripMonth && d.Day() >= tripFirstDay && d.Day() <= tripLastDay {
				continue
			}
			entries = append(entries, g.daily(d)...)
		}
	}
	entries = append(entries, g.trip(first.AddDate(0, tripMonth, 0))...)
	yesterday := last.AddDate(0, 0, -1)
	entries = append(entries, dated{yesterday, rules.Expense{
		Item: "藍牙耳機", SubcategoryID: "electronics", PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard,
		Amount: 5980 * milli, Currency: "JPY", Note: "日本網站",
	}})
	entries = slices.DeleteFunc(entries, func(e dated) bool { return e.date.Before(first) || e.date.After(last) })
	slices.SortStableFunc(entries, func(a, b dated) int { return a.date.Compare(b.date) })

	var previous, current []sentEntry
	for month := range Months {
		monthStart := first.AddDate(0, month, 0)
		previous, current = current, nil
		for w, day := range weekStarts {
			start := monthStart.AddDate(0, 0, day-1)
			if start.After(last) {
				break
			}
			end := monthStart.AddDate(0, 1, -1)
			if w+1 < len(weekStarts) {
				end = monthStart.AddDate(0, 0, weekStarts[w+1]-2)
			}
			changes = nil
			sendAt := at(end)
			var curDay, base time.Time
			step, nth := time.Minute, 0
			for _, e := range entries {
				if e.date.Before(start) || e.date.After(end) {
					continue
				}
				if !e.date.Equal(curDay) {
					curDay, nth = e.date, 0
					base, step = time.Date(curDay.Year(), curDay.Month(), curDay.Day(), 9, 0, 0, 0, today.Location()), time.Minute
					if !curDay.Before(last) {
						base, step = sendAt.Add(-time.Hour), time.Second
					}
				}
				saved := base.Add(time.Duration(nth) * step)
				nth++
				id := g.uuid()
				entry := e.entry(e.date.Format(time.DateOnly))
				current = append(current, sentEntry{id, entry})
				changes = append(changes, rules.NewTransaction{TxID: id, Entry: entry, CreatedAt: saved})
			}
			if month == countMonth+1 {
				countDate := monthStart.AddDate(0, 0, -1).Format(time.DateOnly)
				switch w {
				case 0:
					cc, err := s.cashCount(countDate)
					if err != nil {
						return Summary{}, err
					}
					changes = append(changes, cc)
				case 1:
					forgot := g.twd("補記：夜市小吃", "late-night", "", cash, rules.MethodCash, 180)
					forgot.Date = monthStart.AddDate(0, -1, 15).Format(time.DateOnly)
					changes = append(changes, rules.NewTransaction{TxID: g.uuid(), Entry: forgot})
				}
			}
			if w == 0 {
				changes = append(changes, corrections(previous)...)
				if month == tripMonth+1 {
					changes = append(changes, rules.NewTransaction{TxID: g.uuid(), Entry: rules.Transfer{
						Date: first.AddDate(0, tripMonth, 1).Format(time.DateOnly), Item: "補記：出發前換日圓",
						FromAccountID: bank.ID, ToAccountID: jpyBank.ID, Amount: 8800 * milli, ToAmount: 40000 * milli,
					}})
				}
			}
			if month == Months-1 && end.Compare(last) >= 0 {
				for _, c := range defaults.Categories {
					if c.ID == archivedCategory {
						c.Archived = true
						changes = append(changes, rules.SaveCategory{Category: c})
					}
				}
			}
			if err := s.send(changes, sendAt); err != nil {
				return Summary{}, err
			}
		}
	}

	if n, err := store.GenerateDueRecurring(ctx, last.Format(time.DateOnly), today); err != nil {
		return Summary{}, fmt.Errorf("產生定期交易：%w", err)
	} else if n > 0 {
		s.commits++
	}

	ver, err := store.LedgerVersion(ctx)
	if err != nil {
		return Summary{}, err
	}
	txs, err := store.LiveTxCount(ctx)
	if err != nil {
		return Summary{}, err
	}
	return Summary{Commits: s.commits, Transactions: txs, LedgerVersion: ver}, nil
}

type sentEntry struct {
	id    string
	entry rules.Entry
}

func corrections(previous []sentEntry) []rules.Change {
	var out []rules.Change
	var edited, deleted bool
	for _, s := range previous {
		e, ok := s.entry.(rules.Expense)
		if !ok {
			continue
		}
		switch {
		case !edited && e.SubcategoryID == "lunch":
			e.Amount += 20 * milli
			e.Note = "加了滷蛋"
			out = append(out, rules.EditTransaction{TxID: s.id, Entry: e})
			edited = true
		case !deleted && e.SubcategoryID == "drinks":
			out = append(out, rules.DeleteTransaction{TxID: s.id})
			deleted = true
		}
	}
	return out
}

const countMonth = 1

const maxReads = 5

type writer struct {
	ctx     context.Context
	store   *ledger.Store
	g       *generator
	rates   rules.Rates
	commits int
}

func (w *writer) cashCount(date string) (rules.Change, error) {
	book, err := w.store.AccountBalanceAt(w.ctx, cash.ID, date, "")
	if err != nil {
		return nil, err
	}
	return rules.NewTransaction{TxID: w.g.uuid(), Entry: rules.CashCount{
		Date: date, PaymentAccountID: cash.ID, ActualAmount: max(0, book-book%(100*milli)),
	}}, nil
}

func (w *writer) send(changes []rules.Change, now time.Time) error {
	added := 0
	for i, c := range changes {
		if n, ok := c.(rules.NewTransaction); ok && n.CreatedAt.IsZero() {
			n.CreatedAt = now.Add(time.Duration(added) * time.Second)
			changes[i] = n
			added++
		}
	}
	rates := w.rates
	for range maxReads {
		_, err := w.store.Commit(w.ctx, changes, now, rates)
		var missing *rules.MissingError
		if errors.As(err, &missing) {
			for _, item := range missing.Items {
				rates.Unavailable = append(slices.Clone(rates.Unavailable), rules.RateDay{Currency: item.ID, Date: item.Date})
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("規則套件擋下第 %d 個送出：%w", w.commits+1, err)
		}
		w.commits++
		return nil
	}
	return fmt.Errorf("第 %d 個送出補讀 %d 輪後還缺少匯率", w.commits+1, maxReads)
}

func marketRates(from, to time.Time) rules.Rates {
	jpy, usdRates := map[string]rules.Rate{}, map[string]rules.Rate{}
	for d, i := from, int64(0); !d.After(to); d, i = d.AddDate(0, 0, 1), i+1 {
		day := d.Format(time.DateOnly)
		jpy[day] = rules.Rate(20_500+i%17*50) / 100_000
		usdRates[day] = rules.Rate(3_180+i%11*5) / 100
	}
	return rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": jpy, "USD": usdRates}}
}

func (g *generator) uuid() string {
	a, b := g.rng.Uint64(), g.rng.Uint64()
	a = a&^0xf000 | 0x4000
	b = b&^(0xc<<60) | 0x8<<60
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", a>>32, a>>16&0xffff, a&0xffff, b>>48, b&0xffffffffffff)
}

func (g *generator) between(lo, hi int64) int64 {
	return lo + g.rng.Int64N(hi-lo+1)
}

func (g *generator) chance(p float64) bool {
	return g.rng.Float64() < p
}

func (g *generator) pick(items []string) string {
	return items[g.rng.IntN(len(items))]
}
