package seed

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const Months = 6

const pendingDays = 3

var (
	cash    = rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, Icon: "wallet", SortOrder: 1}
	bank    = rules.PaymentAccount{ID: "bank", Name: "薪轉帳戶", Currency: "TWD", Icon: "landmark", SortOrder: 2}
	digital = rules.PaymentAccount{ID: "digital", Name: "數位帳戶", Currency: "TWD", Icon: "smartphone", SortOrder: 3}
	jpyBank = rules.PaymentAccount{ID: "bank-jpy", Name: "日圓活存", Currency: "JPY", Icon: "landmark", SortOrder: 4}
	jpyCash = rules.PaymentAccount{ID: "cash-jpy", Name: "日圓現金", Currency: "JPY", IsCash: true, Icon: "wallet", SortOrder: 5}
)

const archivedCategory = "learning"

const milli = rules.AmountScale

type generator struct {
	rng       *rand.Rand
	merchants map[string]string
}

type Request struct {
	CommitID      string `json:"commitId"`
	LedgerVersion int    `json:"ledgerVersion"`
	rules.Commit
}

var weekStarts = []int{1, 8, 15, 22}

func Build(today time.Time, defaults Defaults) ([]Request, error) {
	g := &generator{rng: rand.New(rand.NewPCG(168, 168)), merchants: map[string]string{}}
	first := time.Date(today.Year(), today.Month()-Months+1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	s := &sender{
		g:      g,
		ledger: rules.NewLedger(0, rules.Settings{Categories: defaults.Categories, Subcategories: defaults.Subcategories, Tags: defaults.Tags}),
		rates:  marketRates(first, last.AddDate(0, 0, -pendingDays)),
	}
	at := func(d time.Time) time.Time {
		if !d.Before(last) {
			return today
		}
		return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, today.Location())
	}

	var changes []rules.Change
	for _, a := range []rules.PaymentAccount{cash, bank, digital, jpyBank, jpyCash} {
		changes = append(changes, rules.SavePaymentAccount{Account: a})
	}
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
		{Date: opening, PaymentAccountID: jpyBank.ID, Amount: 4300 * milli, OrigAmount: 20000 * milli},
	} {
		changes = append(changes, rules.NewTransaction{TxID: rules.OpeningTxID(o.PaymentAccountID), Entry: o})
	}
	if err := s.send(changes, at(first)); err != nil {
		return nil, err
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
			var day, base time.Time
			step, nth := time.Minute, 0
			for _, e := range entries {
				if e.date.Before(start) || e.date.After(end) {
					continue
				}
				if !e.date.Equal(day) {
					day, nth = e.date, 0
					base, step = time.Date(day.Year(), day.Month(), day.Day(), 9, 0, 0, 0, today.Location()), time.Minute
					if !day.Before(last) {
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
					count, err := s.cashCount(countDate)
					if err != nil {
						return nil, err
					}
					changes = append(changes, count)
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
				return nil, err
			}
		}
	}
	return s.sent, nil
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
			out = append(out, rules.EditTransaction{TxID: s.id, Entry: e, SeenVersion: 1})
			edited = true
		case !deleted && e.SubcategoryID == "drinks":
			out = append(out, rules.DeleteTransaction{TxID: s.id, SeenVersion: 1})
			deleted = true
		}
	}
	return out
}

const countMonth = 1

func (s *sender) cashCount(date string) (rules.Change, error) {
	book, err := s.ledger.BookBalance(cash.ID, date, "")
	if err != nil {
		return nil, err
	}
	return rules.NewTransaction{TxID: s.g.uuid(), Entry: rules.CashCount{
		Date: date, PaymentAccountID: cash.ID, ActualAmount: max(0, book-book%(100*milli)),
	}}, nil
}

const maxReads = 5

type sender struct {
	g      *generator
	ledger rules.Ledger
	rates  rules.Rates
	sent   []Request
}

func (s *sender) send(changes []rules.Change, now time.Time) error {
	version := len(s.sent)
	l := s.ledger
	added := 0
	for i, c := range changes {
		if n, ok := c.(rules.NewTransaction); ok && n.CreatedAt.IsZero() {
			n.CreatedAt = now.Add(time.Duration(added) * time.Second)
			changes[i] = n
			added++
		}
	}
	rates := s.rates
	for range maxReads {
		commit, err := l.Assemble(rules.AssembleInput{Changes: changes, Now: now, Rates: rates, Actor: "seed"})
		var missing *rules.MissingError
		if errors.As(err, &missing) {
			for _, item := range missing.Items {
				switch item.Kind {
				case rules.MissingCurrency:
					l, err = l.WithCurrency(version, item.ID, nil)
				case rules.MissingAccount:
					l, err = l.WithAccount(version, item.ID, nil)
				case rules.MissingMarketRate:
					rates.Unavailable = append(slices.Clone(rates.Unavailable), rules.RateDay{Currency: item.ID, Date: item.Date})
					err = nil
				default:
					return fmt.Errorf("第 %d 個送出缺少 %s %s", version+1, item.Kind, item.ID)
				}
				if err != nil {
					return err
				}
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("規則套件擋下第 %d 個送出：%w", version+1, err)
		}
		s.sent = append(s.sent, Request{CommitID: s.g.uuid(), LedgerVersion: version, Commit: commit})
		s.ledger = l.Apply(commit, version+1)
		return nil
	}
	return fmt.Errorf("第 %d 個送出補讀 %d 輪後還缺少內容", version+1, maxReads)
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
