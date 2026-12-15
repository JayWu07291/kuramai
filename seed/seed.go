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

const Months = 14

const (
	pendingDays    = 3
	fillDaysBefore = 2
)

const (
	countMonth              = 2
	closeOldBankMonth       = 3
	archiveOldBankMonth     = 4
	zeroCountMonth          = 5
	stopRecurringMonth      = 5
	archiveSubcategoryMonth = 6
)

var (
	cash    = rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet", SortOrder: 1}
	bank    = rules.PaymentAccount{ID: "bank", Name: "薪轉帳戶", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark", SortOrder: 2}
	digital = rules.PaymentAccount{ID: "digital", Name: "數位帳戶", Kind: rules.AccountBank, Currency: "TWD", Icon: "smartphone", SortOrder: 3}
	icCard  = rules.PaymentAccount{ID: "ic-card", Name: "悠遊卡", Kind: rules.AccountICCard, Currency: "TWD", Icon: "train-front", SortOrder: 4}
	suica   = rules.PaymentAccount{ID: "suica", Name: "Suica", Kind: rules.AccountICCard, Currency: "JPY", Icon: "train-front", SortOrder: 5}
	broker  = rules.PaymentAccount{ID: "broker", Name: "投資帳戶", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "bank", Icon: "trending-up", SortOrder: 6}
	jpyBank = rules.PaymentAccount{ID: "bank-jpy", Name: "日圓活存", Kind: rules.AccountBank, Currency: "JPY", Icon: "landmark", SortOrder: 7}
	jpyCash = rules.PaymentAccount{ID: "cash-jpy", Name: "日圓現金", Kind: rules.AccountCash, Currency: "JPY", Icon: "wallet", SortOrder: 8}
	usdBank = rules.PaymentAccount{ID: "bank-usd", Name: "美元活存", Kind: rules.AccountBank, Currency: "USD", Icon: "landmark", SortOrder: 9}
	oldBank = rules.PaymentAccount{ID: "old-bank", Name: "舊薪轉帳戶", Kind: rules.AccountBank, Currency: "TWD", Icon: "building-2", SortOrder: 10}

	coffeeSub     = rules.Subcategory{ID: "coffee", CategoryID: "food", Kind: rules.KindExpense, Name: "咖啡", Icon: "coffee", Swatch: 1, SortOrder: 7}
	fitnessSub    = rules.Subcategory{ID: "fitness", CategoryID: "health", Kind: rules.KindExpense, Name: "運動健身", Icon: "heart", Swatch: 7, SortOrder: 3}
	oldClubSub    = rules.Subcategory{ID: "old-club", CategoryID: "entertainment", Kind: rules.KindExpense, Name: "社團活動", Icon: "users", Swatch: 3, SortOrder: 6}
	secondhandSub = rules.Subcategory{ID: "secondhand", CategoryID: "trade", Kind: rules.KindIncome, Name: "二手拍賣", Icon: "hand-coins", Swatch: 6, SortOrder: 1}

	tripTag      = rules.Tag{ID: "trip", Name: "旅行-東京"}
	fixedTag     = rules.Tag{ID: "fixed", Name: "固定開銷"}
	socialTag    = rules.Tag{ID: "social", Name: "聚餐社交"}
	workTag      = rules.Tag{ID: "work", Name: "工作學習"}
	reimburseTag = rules.Tag{ID: "reimbursable", Name: "待報帳"}
)

const archivedCategory = "learning"

const stoppedRecurringID = "rec-stopped-cloud"

const skippedRecurringID = "rec-weekly-coffee"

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
	taipei := time.FixedZone("Asia/Taipei", 8*60*60)
	t := today.In(taipei)
	noon := time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, taipei)
	first := time.Date(noon.Year(), noon.Month()-Months+1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(noon.Year(), noon.Month(), noon.Day(), 0, 0, 0, 0, time.UTC)
	defaults := DefaultSettings()
	s := &writer{
		ctx:   ctx,
		store: store,
		g:     g,
		rates: marketRates(first, last.AddDate(0, 0, -pendingDays)),
	}
	at := func(d time.Time) time.Time {
		if !d.Before(last) {
			return noon
		}
		return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, noon.Location())
	}

	changes := g.setupChanges(first, last)
	if err := s.send(changes, at(first)); err != nil {
		return Summary{}, err
	}

	entries := g.collectEntries(first, last)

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
					base, step = time.Date(curDay.Year(), curDay.Month(), curDay.Day(), 9, 0, 0, 0, noon.Location()), time.Minute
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
			win := weekWindow{month: month, week: w, first: first, monthStart: monthStart, end: end, last: last}
			extra, err := s.milestoneChanges(win, previous, defaults)
			if err != nil {
				return Summary{}, err
			}
			changes = append(changes, extra...)
			if err := s.send(changes, sendAt); err != nil {
				return Summary{}, err
			}
			if month == stopRecurringMonth && w == len(weekStarts)-1 {
				if err := s.generateRecurring(end.Format(time.DateOnly), sendAt); err != nil {
					return Summary{}, fmt.Errorf("產生中期定期交易：%w", err)
				}
				midChanges := []rules.Change{rules.StopRecurringRule{ID: stoppedRecurringID}}
				if skipTxID, err := s.latestRecurringTxID(monthStart.Format("2006-01"), skippedRecurringID); err != nil {
					return Summary{}, err
				} else if skipTxID != "" {
					midChanges = append(midChanges, rules.DeleteTransaction{TxID: skipTxID})
				}
				if err := s.send(midChanges, sendAt.Add(time.Minute)); err != nil {
					return Summary{}, err
				}
			}
		}
	}

	if err := s.generateRecurring(last.Format(time.DateOnly), noon); err != nil {
		return Summary{}, fmt.Errorf("產生定期交易：%w", err)
	}

	fillDay := last.AddDate(0, 0, -fillDaysBefore).Format(time.DateOnly)
	if n, err := ledger.FillPendingRates(ctx, store, singleRateFetcher{currency: "JPY", date: fillDay, rate: 0.2115}, noon.Add(2*time.Minute)); err != nil {
		return Summary{}, fmt.Errorf("補算待補算匯率：%w", err)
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

func (g *generator) setupChanges(first, last time.Time) []rules.Change {
	var changes []rules.Change
	for _, a := range []rules.PaymentAccount{cash, bank, digital, icCard, suica, broker, jpyBank, jpyCash, usdBank, oldBank} {
		changes = append(changes, rules.SavePaymentAccount{Account: a})
	}
	for _, sub := range []rules.Subcategory{coffeeSub, fitnessSub, oldClubSub, secondhandSub} {
		changes = append(changes, rules.SaveSubcategory{Subcategory: sub})
	}
	for _, tag := range []rules.Tag{tripTag, fixedTag, socialTag, workTag, reimburseTag} {
		changes = append(changes, rules.SaveTag{Tag: tag})
	}
	for _, name := range merchantNames {
		id := g.uuid()
		g.merchants[name] = id
		changes = append(changes, rules.SaveMerchant{Merchant: rules.Merchant{ID: id, Name: name}})
	}
	opening := first.Format(time.DateOnly)
	for _, o := range []rules.OpeningBalance{
		{Date: opening, PaymentAccountID: cash.ID, Amount: 4500 * milli},
		{Date: opening, PaymentAccountID: bank.ID, Amount: 120000 * milli},
		{Date: opening, PaymentAccountID: digital.ID, Amount: 18000 * milli},
		{Date: opening, PaymentAccountID: icCard.ID, Amount: 600 * milli},
		{Date: opening, PaymentAccountID: suica.ID, Amount: 3000 * milli},
		{Date: opening, PaymentAccountID: broker.ID, Amount: 150000 * milli},
		{Date: opening, PaymentAccountID: jpyBank.ID, Amount: 30000 * milli},
		{Date: opening, PaymentAccountID: jpyCash.ID, Amount: 5000 * milli},
		{Date: opening, PaymentAccountID: usdBank.ID, Amount: 450 * milli},
		{Date: opening, PaymentAccountID: oldBank.ID, Amount: 15000 * milli},
	} {
		changes = append(changes, rules.NewTransaction{TxID: rules.OpeningTxID(o.PaymentAccountID), Entry: o})
	}
	changes = append(changes,
		rules.SaveBudget{Budget: rules.Budget{
			Total: 52000 * milli,
			ByCategory: map[string]int64{
				"food":          12000 * milli,
				"shopping":      6000 * milli,
				"entertainment": 5000 * milli,
				"transport":     4000 * milli,
				"living":        15000 * milli,
			},
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-streaming", Kind: rules.KindExpense, SubcategoryID: "subscriptions",
			AccountID: digital.ID, PaymentMethod: rules.MethodCard, MerchantID: g.merchants["影音串流"],
			Item: "影音串流月費", Amount: 390 * milli, Currency: rules.HomeCurrency, TagIDs: []string{fixedTag.ID},
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{3}, StartDate: opening, EndKind: rules.EndNever,
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-digital-transfer", Kind: rules.KindTransfer,
			AccountID: bank.ID, ToAccountID: digital.ID,
			Item: "定期轉入數位帳戶", Amount: 8000 * milli, Currency: rules.HomeCurrency,
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5}, StartDate: opening, EndKind: rules.EndNever,
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-allowance", Kind: rules.KindIncome, SubcategoryID: "family",
			AccountID: digital.ID,
			Item:      "固定津貼", Amount: 3000 * milli, Currency: rules.HomeCurrency,
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{10}, StartDate: opening, EndKind: rules.EndNever,
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: skippedRecurringID, Kind: rules.KindExpense, SubcategoryID: coffeeSub.ID,
			AccountID: digital.ID, PaymentMethod: rules.MethodEPay, MerchantID: g.merchants["街角咖啡館"],
			Item: "週一提神美式", Amount: 95 * milli, Currency: rules.HomeCurrency,
			Freq: rules.FreqWeekly, Interval: 1, Weekdays: []int{1}, StartDate: opening, EndKind: rules.EndNever,
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-gym-count", Kind: rules.KindExpense, SubcategoryID: fitnessSub.ID,
			AccountID: bank.ID, PaymentMethod: rules.MethodCard, MerchantID: g.merchants["健身房"],
			Item: "健身房會籍", Amount: 1288 * milli, Currency: rules.HomeCurrency, TagIDs: []string{fixedTag.ID},
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{15}, StartDate: opening, EndKind: rules.EndCount, EndCount: 24,
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-yearly-tool", Kind: rules.KindExpense, SubcategoryID: "software",
			AccountID: bank.ID, PaymentMethod: rules.MethodCard, MerchantID: g.merchants["軟體市集"],
			Item: "開發工具年費", Amount: 1490 * milli, Currency: rules.HomeCurrency, TagIDs: []string{workTag.ID},
			Freq: rules.FreqYearly, Interval: 1, YearMonth: int(first.Month()), YearDay: 18, StartDate: opening, EndKind: rules.EndNever,
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-music-until", Kind: rules.KindExpense, SubcategoryID: "subscriptions",
			AccountID: digital.ID, PaymentMethod: rules.MethodCard, MerchantID: g.merchants["音樂串流"],
			Item: "音樂串流月費", Amount: 199 * milli, Currency: rules.HomeCurrency, TagIDs: []string{fixedTag.ID},
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{20}, StartDate: opening,
			EndKind: rules.EndUntil, EndDate: last.AddDate(0, 6, 0).Format(time.DateOnly),
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: stoppedRecurringID, Kind: rules.KindExpense, SubcategoryID: "cloud-services",
			AccountID: bank.ID, PaymentMethod: rules.MethodCard, MerchantID: g.merchants["雲端硬碟"],
			Item: "舊雲端方案", Amount: 150 * milli, Currency: rules.HomeCurrency, TagIDs: []string{fixedTag.ID},
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{12}, StartDate: opening, EndKind: rules.EndNever,
		}},
	)
	return changes
}

func (g *generator) collectEntries(first, last time.Time) []dated {
	var entries []dated
	streakStart := last.AddDate(0, 0, -20)
	for month := range Months {
		start := first.AddDate(0, month, 0)
		entries = append(entries, g.monthly(start, month, last)...)
		for d := start; d.Month() == start.Month() && !d.After(last); d = d.AddDate(0, 0, 1) {
			if month == tripMonth && d.Day() >= tripFirstDay && d.Day() <= tripLastDay {
				continue
			}
			dayEntries := g.daily(d)
			if len(dayEntries) == 0 && !d.Before(streakStart) {
				dayEntries = append(dayEntries, on(d, g.twd("雞腿便當", "lunch", "學餐便當", cash, rules.MethodCash, 95)))
			}
			entries = append(entries, dayEntries...)
		}
	}
	entries = append(entries, g.trip(first.AddDate(0, tripMonth, 0))...)
	entries = append(entries, g.recentHighlights(last)...)
	entries = slices.DeleteFunc(entries, func(e dated) bool { return e.date.Before(first) || e.date.After(last) })
	slices.SortStableFunc(entries, func(a, b dated) int { return a.date.Compare(b.date) })
	return entries
}

type weekWindow struct {
	month      int
	week       int
	first      time.Time
	monthStart time.Time
	end        time.Time
	last       time.Time
}

func (w *writer) milestoneChanges(win weekWindow, previous []sentEntry, defaults Defaults) ([]rules.Change, error) {
	var changes []rules.Change
	prevMonthEnd := win.monthStart.AddDate(0, 0, -1).Format(time.DateOnly)

	if win.month == countMonth+1 {
		switch win.week {
		case 0:
			if err := w.appendCashCount(&changes, cash.ID, prevMonthEnd, 100*milli); err != nil {
				return nil, err
			}
		case 1:
			forgot := w.g.twd("補記：夜市小吃", "late-night", "", cash, rules.MethodCash, 180)
			forgot.Date = win.monthStart.AddDate(0, -1, 15).Format(time.DateOnly)
			forgot.Note = "盤點後想起來的漏記"
			changes = append(changes, rules.NewTransaction{TxID: w.g.uuid(), Entry: forgot})
		}
	}

	if win.month == closeOldBankMonth && win.week == 0 {
		closeDate := dayOf(win.monthStart, 4)
		if !closeDate.After(win.last) {
			bal, err := w.store.AccountBalanceAt(w.ctx, oldBank.ID, closeDate.Format(time.DateOnly), "")
			if err != nil {
				return nil, err
			}
			if bal > 0 {
				changes = append(changes, rules.NewTransaction{TxID: w.g.uuid(), Entry: rules.Transfer{
					Date: closeDate.Format(time.DateOnly), Item: "舊帳戶結清轉入",
					FromAccountID: oldBank.ID, ToAccountID: bank.ID, Amount: bal, Note: "封存舊薪轉帳戶前結清",
				}})
			}
		}
	}

	if win.month == archiveOldBankMonth && win.week == 0 {
		archived := oldBank
		archived.Archived = true
		changes = append(changes, rules.SavePaymentAccount{Account: archived})
	}

	if win.month == zeroCountMonth+1 && win.week == 1 {
		if err := w.appendCashCount(&changes, cash.ID, prevMonthEnd, 0); err != nil {
			return nil, err
		}
	}

	if win.month == archiveSubcategoryMonth && win.week == 0 {
		archived := oldClubSub
		archived.Archived = true
		changes = append(changes, rules.SaveSubcategory{Subcategory: archived})
	}

	if win.week == 0 {
		changes = append(changes, corrections(previous)...)
		if win.month == tripMonth+1 {
			changes = append(changes, rules.NewTransaction{TxID: w.g.uuid(), Entry: rules.Transfer{
				Date: win.first.AddDate(0, tripMonth, 1).Format(time.DateOnly), Item: "補記：出發前換日圓",
				FromAccountID: bank.ID, ToAccountID: jpyBank.ID, Amount: 8800 * milli, ToAmount: 40000 * milli,
				TagIDs: []string{tripTag.ID},
			}})
			if err := w.appendCashCount(&changes, jpyCash.ID, prevMonthEnd, 320*milli); err != nil {
				return nil, err
			}
		}
		if win.month == Months-1 {
			if err := w.appendCashCount(&changes, cash.ID, prevMonthEnd, 120*milli); err != nil {
				return nil, err
			}
		}
	}

	if win.month == Months-1 && win.end.Compare(win.last) >= 0 {
		for _, c := range defaults.Categories {
			if c.ID == archivedCategory {
				c.Archived = true
				changes = append(changes, rules.SaveCategory{Category: c})
			}
		}
	}
	return changes, nil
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
		if !ok || e.Amount <= 0 || e.Currency != rules.HomeCurrency {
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

const maxReads = 5

type writer struct {
	ctx     context.Context
	store   *ledger.Store
	g       *generator
	rates   rules.Rates
	commits int
}

func (w *writer) appendCashCount(changes *[]rules.Change, accountID, date string, diff int64) error {
	book, err := w.store.AccountBalanceAt(w.ctx, accountID, date, "")
	if err != nil {
		return err
	}
	actual := book
	if diff > 0 {
		actual = max(0, book-diff)
	}
	*changes = append(*changes, rules.NewTransaction{TxID: w.g.uuid(), Entry: rules.CashCount{
		Date: date, PaymentAccountID: accountID, ActualAmount: actual,
	}})
	return nil
}

func (w *writer) latestRecurringTxID(month, recurringID string) (string, error) {
	txs, err := w.store.RecentTransactions(w.ctx, month, 200)
	if err != nil {
		return "", err
	}
	for _, tv := range txs {
		if tv.Row.RecurringID != nil && *tv.Row.RecurringID == recurringID {
			return tv.Row.ID, nil
		}
	}
	return "", nil
}

func (w *writer) generateRecurring(day string, now time.Time) error {
	n, err := w.store.GenerateDueRecurringWithID(w.ctx, day, now, w.g.uuid)
	if err != nil {
		return err
	}
	if n > 0 {
		w.commits++
	}
	return nil
}

type singleRateFetcher struct {
	currency string
	date     string
	rate     rules.Rate
}

func (f singleRateFetcher) MarketRate(_ context.Context, currency, date string) (rules.Rate, error) {
	if currency == f.currency && date == f.date {
		return f.rate, nil
	}
	return 0, errors.New("rate unavailable")
}

func (w *writer) send(changes []rules.Change, now time.Time) error {
	if len(changes) == 0 {
		return nil
	}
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
	jpy, usdRates, eurRates := map[string]rules.Rate{}, map[string]rules.Rate{}, map[string]rules.Rate{}
	for d, i := from, int64(0); !d.After(to); d, i = d.AddDate(0, 0, 1), i+1 {
		day := d.Format(time.DateOnly)
		jpy[day] = rules.Rate(20_500+i%17*50) / 100_000
		usdRates[day] = rules.Rate(3_180+i%11*5) / 100
		eurRates[day] = rules.Rate(3_420+i%13*5) / 100
	}
	return rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": jpy, "USD": usdRates, "EUR": eurRates}}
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
