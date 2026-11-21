package rules

import (
	"fmt"
	"maps"
	"slices"
	"sort"
)

type fxPool struct {
	fxState
	shortfalls, waiting []*outflow
}

type walkState struct {
	pools                        map[string]*fxPool
	books                        map[string]int64
	openings                     map[string]string
	readCurrencies, readAccounts map[string]bool
	beforeOpening                string
	out                          *outflow
	in                           *inflow
}

func newWalkState(openings map[string]string) *walkState {
	return &walkState{pools: map[string]*fxPool{}, books: map[string]int64{}, openings: openings}
}

func (s *walkState) reset() {
	s.readCurrencies, s.readAccounts, s.beforeOpening = map[string]bool{}, map[string]bool{}, ""
	s.out, s.in = nil, nil
}

func (s *walkState) poolOf(currency string) *fxPool {
	p := s.pools[currency]
	if p == nil {
		p = &fxPool{}
		s.pools[currency] = p
	}
	return p
}

func (s *walkState) flow() {
	if o := s.out; o != nil {
		p := s.poolOf(o.currency)
		switch {
		case o.waits:
			p.waiting = append(p.waiting, o)
		default:
			p.balance -= o.covered
			p.cost -= o.paid
			if o.short > 0 {
				p.shortfalls = append(p.shortfalls, o)
			}
		}
	}
	if in := s.in; in != nil {
		p := s.poolOf(in.currency)
		for _, w := range p.waiting {
			w.filled = int64(mulDivRound(uint64(w.short), uint64(in.home), uint64(in.orig)))
			w.short = 0
			if w.enters {
				p.receive(w.orig, w.filled)
			}
		}
		p.waiting = nil
		p.receive(in.orig, in.home)
	}
}

func (p *fxPool) receive(orig, home int64) {
	for len(p.shortfalls) > 0 && orig > 0 {
		o := p.shortfalls[0]
		part := min(o.short, orig)
		share := home
		if part != orig {
			share = int64(mulDivRound(uint64(part), uint64(home), uint64(orig)))
		}
		o.short -= part
		o.filled += share
		orig -= part
		home -= share
		if o.short == 0 {
			p.shortfalls = p.shortfalls[1:]
		}
	}
	p.balance += orig
	p.cost += home
}

func (s *walkState) add(date string, postings []PostingRow, accounts map[string]PaymentAccount) {
	for _, p := range postings {
		if p.PaymentAccountID == nil {
			continue
		}
		a := accounts[*p.PaymentAccountID]
		if a.IsCash && date >= s.openings[a.ID] {
			s.books[a.ID] += sideOf(p.OrigAmount, p.Amount)
		}
	}
}

func (u usable) pool(currency string) fxState {
	if u.state == nil {
		return fxState{}
	}
	u.state.readCurrencies[currency] = true
	return u.state.poolOf(currency).fxState
}

func (u usable) book(accountID string) int64 {
	if u.state == nil {
		return 0
	}
	u.state.readAccounts[accountID] = true
	return u.state.books[accountID]
}

func (u usable) counted(accountID, date string) bool {
	if !u.inPool(accountID, date) {
		u.state.beforeOpening = u.state.openings[accountID]
		return false
	}
	return true
}

func (u usable) inPool(accountID, date string) bool {
	return u.state == nil || date >= u.state.openings[accountID]
}

func (u usable) spend(currency string, orig int64, counted bool, postings []PostingRow, set setter) []PostingRow {
	covered, paid := u.pool(currency).pay(orig)
	o := &outflow{currency: currency, orig: orig, covered: covered, paid: paid, short: orig - covered, set: set}
	var rate *int64
	if o.short > 0 {
		if r, ok := u.market(); ok {
			rate = &r
		}
	}
	set(postings, o.value(rate))
	if counted && u.state != nil {
		u.state.out = o
	}
	return postings
}

func (u usable) receive(currency string, orig int64, counted bool, postings []PostingRow, set setter) []PostingRow {
	var v fxValue
	if r, ok := u.market(); ok {
		v = atRate(orig, r)
		if counted && u.state != nil {
			u.state.in = &inflow{currency: currency, orig: orig, home: v.amount}
		}
	}
	set(postings, v)
	return postings
}

func (u usable) addInflow(currency string, orig, home int64) {
	if u.state != nil && orig > 0 {
		u.state.in = &inflow{currency: currency, orig: orig, home: home}
	}
}

func (u usable) moved(currency string, orig int64) fxValue {
	if s := u.pool(currency); s.balance > 0 {
		amount := mulDivSigned(orig, max(s.cost, 0), s.balance)
		return fxValue{amount: amount, rate: rateOf(amount, orig)}
	}
	if r, ok := u.market(); ok {
		v := atRate(orig, r)
		v.estimate = true
		return v
	}
	return fxValue{estimate: true}
}

func (u usable) await(currency string, orig int64, enters bool, postings []PostingRow) []PostingRow {
	o := &outflow{currency: currency, orig: orig, short: orig, set: pair(1), waits: true, enters: enters}
	var rate *int64
	if r, ok := u.market(); ok {
		rate = &r
	}
	o.set(postings, o.value(rate))
	if u.state != nil {
		u.state.out = o
	}
	return postings
}

func atRate(orig, rate int64) fxValue {
	amount := mulDivSigned(orig, rate, estimateDivisor)
	return fxValue{amount: amount, rate: rateOf(amount, orig)}
}

type replayTx struct {
	row         TransactionRow
	entry       Entry
	adopt       bool
	target      bool
	rate        *int64
	requireRate bool
}

type walked struct {
	id                 string
	b                  built
	adopt, requireRate bool
	entry              Entry
	out                *outflow
}

func (w *walked) settle(rates Rates, accounts map[string]PaymentAccount, need *missing) {
	o := w.out
	if o.short > 0 && w.b.rate == nil && w.adopt && w.requireRate {
		if day, ok := marketDayOf(w.entry, accounts); ok {
			w.b.rate = need.required(rates, day)
		}
	}
	o.set(w.b.postings, o.value(w.b.rate))
	w.b.needsRate = o.short > 0
	w.b.pending = w.b.needsRate && w.b.rate == nil
	if w.b.pending {
		for i := range w.b.postings {
			w.b.postings[i].FxRate = nil
		}
	}
}

type scope struct {
	currencies, accounts map[string]bool
}

func (s *scope) covers(st *walkState) bool {
	if s == nil {
		return true
	}
	for c := range st.readCurrencies {
		if !s.currencies[c] {
			return false
		}
	}
	for a := range st.readAccounts {
		if !s.accounts[a] {
			return false
		}
	}
	return true
}

func walk(txs []replayTx, s Settings, rates Rates, openings map[string]string, sc *scope) ([]walked, *walkState, error) {
	accounts := accountsByID(s)
	sort.SliceStable(txs, func(i, j int) bool {
		a, b := txs[i].row, txs[j].row
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if ra, rb := dayRank(txs[i].entry, accounts), dayRank(txs[j].entry, accounts); ra != rb {
			return ra < rb
		}
		if a.CreatedAt != b.CreatedAt {
			return a.CreatedAt < b.CreatedAt
		}
		return a.ID < b.ID
	})
	state := newWalkState(openings)
	var all []*walked
	need := &missing{}
	for _, tx := range txs {
		state.reset()
		u := usable{Settings: s, rate: tx.rate, state: state}
		b, err := build(tx.entry, u)
		if err != nil {
			return nil, nil, fmt.Errorf("重放交易 %s：%w", tx.row.ID, err)
		}
		if tx.target && state.beforeOpening != "" {
			return nil, nil, inputError(CodeBeforeOpeningDate, fmt.Sprintf("這個外幣帳戶的開帳日是 %s，交易日不能比它早", state.beforeOpening))
		}
		stateful := len(state.readCurrencies)+len(state.readAccounts) > 0
		adopt := tx.adopt || (stateful && sc.covers(state))
		if adopt && b.pending && tx.requireRate && state.out == nil {
			day, _ := marketDayOf(tx.entry, accounts)
			if rate := need.required(rates, day); rate != nil {
				state.reset()
				u.rate = rate
				if b, err = build(tx.entry, u); err != nil {
					return nil, nil, fmt.Errorf("重放交易 %s：%w", tx.row.ID, err)
				}
			}
		}
		all = append(all, &walked{id: tx.row.ID, b: b, adopt: adopt, requireRate: tx.requireRate, entry: tx.entry, out: state.out})
		state.flow()
		state.add(tx.row.Date, b.postings, accounts)
	}
	var out []walked
	for _, w := range all {
		if w.out != nil {
			w.settle(rates, accounts, need)
		}
		if w.adopt {
			out = append(out, *w)
		}
	}
	if err := need.err(); err != nil {
		return nil, nil, err
	}
	return out, state, nil
}

func dayRank(e Entry, accounts map[string]PaymentAccount) int {
	switch e := e.(type) {
	case OpeningBalance:
		return 0
	case Income:
		if accounts[e.PaymentAccountID].Currency != HomeCurrency {
			return 1
		}
	case Transfer:
		if accounts[e.FromAccountID].Currency == HomeCurrency && accounts[e.ToAccountID].Currency != HomeCurrency {
			return 1
		}
	case CashCount:
		return 3
	}
	return 2
}

func openingsOf(entries map[string]Entry) map[string]string {
	openings := map[string]string{}
	for _, e := range entries {
		if o, ok := e.(OpeningBalance); ok {
			openings[o.PaymentAccountID] = o.Date
		}
	}
	return openings
}

func Replay(version int, s Settings, txs []StoredTransaction) (Ledger, error) {
	l := NewLedger(version, s)
	for _, c := range Currencies {
		if c != HomeCurrency {
			l.currencies[c] = true
		}
	}
	for _, a := range s.PaymentAccounts {
		l.accounts[a.ID] = true
	}
	for _, t := range txs {
		l.txs[t.ID] = t
	}
	entries := map[string]Entry{}
	var all []replayTx
	for _, t := range l.live() {
		e, err := Decode(t)
		if err != nil {
			return Ledger{}, err
		}
		entries[t.ID] = e
		all = append(all, replayTx{row: t.TransactionRow, entry: e, adopt: true, rate: marketRateOf(t)})
	}
	results, _, err := walk(all, s, Rates{}, openingsOf(entries), nil)
	if err != nil {
		return Ledger{}, err
	}
	for _, r := range results {
		t := l.txs[r.id]
		l.txs[r.id] = r.b.stored(r.id, t.CreatedAt, t.UpdatedAt, t.Version)
	}
	return l, nil
}

func (b built) stored(txID, createdAt, updatedAt string, version int) StoredTransaction {
	t := StoredTransaction{TransactionRow: b.row(txID, createdAt, updatedAt), Version: version}
	for _, p := range b.postingsOf(txID) {
		t.Postings = append(t.Postings, StoredPosting{
			PaymentAccountID: p.PaymentAccountID, SubcategoryID: p.SubcategoryID, Amount: p.Amount,
			OrigCurrency: p.OrigCurrency, OrigAmount: p.OrigAmount, FxRate: p.FxRate, IsEstimate: p.IsEstimate,
		})
	}
	return t
}

func Diff(a, b Ledger) []string {
	ids := map[string]bool{}
	for id := range a.txs {
		ids[id] = true
	}
	for id := range b.txs {
		ids[id] = true
	}
	var out []string
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		x, okA := a.txs[id]
		y, okB := b.txs[id]
		if !okA || !okB || !sameResult(x, y) {
			out = append(out, id)
		}
	}
	return out
}

func sameResult(x, y StoredTransaction) bool {
	if (x.DeletedAt == nil) != (y.DeletedAt == nil) {
		return false
	}
	if x.DeletedAt != nil {
		return true
	}
	if x.Kind != y.Kind || x.Date != y.Date || x.Item != y.Item || !samePtr(x.MerchantID, y.MerchantID) || !samePtr(x.Note, y.Note) ||
		!samePtr(x.PaymentMethod, y.PaymentMethod) || !samePtr(x.ActualAmount, y.ActualAmount) || x.PendingFill != y.PendingFill {
		return false
	}
	if len(x.Postings) != len(y.Postings) {
		return false
	}
	for i, p := range x.Postings {
		q := y.Postings[i]
		if !samePtr(p.PaymentAccountID, q.PaymentAccountID) || !samePtr(p.SubcategoryID, q.SubcategoryID) || p.Amount != q.Amount ||
			!samePtr(p.OrigCurrency, q.OrigCurrency) || !samePtr(p.OrigAmount, q.OrigAmount) || p.IsEstimate != q.IsEstimate {
			return false
		}
	}
	return true
}

func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func accountsByID(s Settings) map[string]PaymentAccount {
	out := map[string]PaymentAccount{}
	for _, a := range s.PaymentAccounts {
		out[a.ID] = a
	}
	return out
}
