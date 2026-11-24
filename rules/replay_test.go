package rules_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func storedLunch(postings ...rules.StoredPosting) rules.StoredTransaction {
	return rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{
			ID: "lunch", Kind: string(rules.KindExpense), Date: "2027-03-03", Item: "午餐",
			CreatedAt: "2027-03-03T00:00:00Z", UpdatedAt: "2027-03-03T00:00:00Z",
			Input: rules.InputOf(fxLunch("2027-03-03", jpyCash.ID, 1000*yen)),
		},
		Version:  1,
		Postings: postings,
	}
}

func jpyPosting(account, subcategory string, amount, orig, rate int64) rules.StoredPosting {
	currency := "JPY"
	p := rules.StoredPosting{Amount: amount, OrigCurrency: &currency, OrigAmount: &orig, FxRate: &rate}
	if account != "" {
		p.PaymentAccountID = &account
	} else {
		p.SubcategoryID = &subcategory
	}
	return p
}

func ledgerWith(t *testing.T, tx rules.StoredTransaction) rules.Ledger {
	t.Helper()
	l, err := rules.NewLedger(0, fxSettings()).WithTransactions(0, []rules.StoredTransaction{tx})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestDiffReportsATransactionWhoseOrigAmountDiffers(t *testing.T) {
	a := ledgerWith(t, storedLunch(jpyPosting("", "lunch", 290, 1000*yen, 29_000_000), jpyPosting(jpyCash.ID, "", -290, -1000*yen, 29_000_000)))
	b := ledgerWith(t, storedLunch(jpyPosting("", "lunch", 290, 900*yen, 29_000_000), jpyPosting(jpyCash.ID, "", -290, -900*yen, 29_000_000)))
	if got := rules.Diff(a, b); !reflect.DeepEqual(got, []string{"lunch"}) {
		t.Errorf("比對的結果是 %v，要 [lunch]", got)
	}
}

func TestDiffReportsATransactionWhosePostingCountDiffers(t *testing.T) {
	a := ledgerWith(t, storedLunch(jpyPosting("", "lunch", 290, 1000*yen, 29_000_000), jpyPosting(jpyCash.ID, "", -290, -1000*yen, 29_000_000)))
	b := ledgerWith(t, storedLunch(jpyPosting("", "lunch", 290, 1000*yen, 29_000_000)))
	if got := rules.Diff(a, b); !reflect.DeepEqual(got, []string{"lunch"}) {
		t.Errorf("比對的結果是 %v，要 [lunch]", got)
	}
}

func TestDiffIgnoresAFxRateDifference(t *testing.T) {
	a := ledgerWith(t, storedLunch(jpyPosting("", "lunch", 290, 1000*yen, 29_000_000), jpyPosting(jpyCash.ID, "", -290, -1000*yen, 29_000_000)))
	b := ledgerWith(t, storedLunch(jpyPosting("", "lunch", 290, 1000*yen, 29_010_000), jpyPosting(jpyCash.ID, "", -290, -1000*yen, 29_010_000)))
	if got := rules.Diff(a, b); len(got) != 0 {
		t.Errorf("比對的結果是 %v，只有 fx_rate 不同時要沒有", got)
	}
}

func TestEditingAStatelessTransactionSendsNoCascade(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500*twd, 50000*yen),
		rules.NewTransaction{TxID: "bank", Entry: expense("2027-03-02", "dinner", twdBank.ID, 500)},
	)
	stale := storedLunch(jpyPosting("", "lunch", 999, 1000*yen, 99_900_000), jpyPosting(jpyCash.ID, "", -999, -1000*yen, 99_900_000))
	l, err := l.WithTransactions(l.Version(), []rules.StoredTransaction{stale})
	if err != nil {
		t.Fatal(err)
	}
	bank := expense("2027-03-02", "dinner", twdBank.ID, 500)
	bank.Note = "補備註"
	commit, _ := fxSend(t, l, nil, rules.EditTransaction{TxID: "bank", Entry: bank, SeenVersion: 1})
	var ids []string
	for _, r := range commit.Rows.Transactions {
		ids = append(ids, r.ID)
	}
	if !reflect.DeepEqual(ids, []string{"bank"}) {
		t.Errorf("送出的交易列是 %v，要只有修改的支出", ids)
	}
}

func TestEditingAForeignTransactionReplaysTheCurrency(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500*twd, 50000*yen),
		payLunch("pay", "2027-03-02", 1000*yen),
	)
	stale := storedLunch(jpyPosting("", "lunch", 999, 1000*yen, 99_900_000), jpyPosting(jpyCash.ID, "", -999, -1000*yen, 99_900_000))
	l, err := l.WithTransactions(l.Version(), []rules.StoredTransaction{stale})
	if err != nil {
		t.Fatal(err)
	}
	_, l = fxSend(t, l, nil, rules.EditTransaction{TxID: "pay", Entry: fxLunch("2027-03-02", jpyCash.ID, 2000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "lunch"); got != 290*twd {
		t.Errorf("連帶交易的台幣金額是 %d，要依換匯成本重放成 290000", got)
	}
}

func TestReplayIgnoresTheStoredResults(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500*twd, 50000*yen),
		payLunch("pay", "2027-03-02", 1000*yen),
	)
	txs := l.Transactions()
	for i := range txs {
		txs[i].Item = "被改掉的品項"
		txs[i].Postings = nil
	}
	r, err := rules.Replay(l.Version(), l.Settings(), txs)
	if err != nil {
		t.Fatal(err)
	}
	if got := rules.Diff(l, r); len(got) != 0 {
		t.Errorf("重放後結果不同的交易是 %v，要沒有", got)
	}
}

var propertySeeds = []uint64{1, 2, 3, 5, 8, 13, 21, 34}

var propertyRates = market{"JPY": {"2027-03-01": 21_000_000, "2027-03-03": 22_000_000, "2027-03-05": 21_340_000, "2027-03-07": 23_000_000}}

var everyDayRates = market{"JPY": {"2027-03-01": 21_000_000, "2027-03-02": 21_500_000, "2027-03-03": 22_000_000, "2027-03-04": 21_800_000,
	"2027-03-05": 21_340_000, "2027-03-06": 22_600_000, "2027-03-07": 23_000_000, "2027-03-08": 22_200_000}}

func propertyLedger(t *testing.T) rules.Ledger {
	t.Helper()
	s := fxSettings()
	s.Tags = []rules.Tag{{ID: "trip", Name: "旅行"}}
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	return ledgerOf(t, s)
}

type gen struct {
	r *rand.Rand
}

func newGen(seed uint64) gen {
	return gen{rand.New(rand.NewPCG(seed, seed*7919+1))}
}

func (g gen) date() string {
	return fmt.Sprintf("2027-03-%02d", 1+g.r.IntN(8))
}

func (g gen) pick(options ...string) string {
	return options[g.r.IntN(len(options))]
}

func (g gen) tags() []string { return []string{"trip"}[g.r.IntN(2):] }

func (g gen) categorized() rules.Entry {
	d := g.date()
	switch g.r.IntN(5) {
	case 0:
		e := expense(d, g.pick("lunch", "dinner"), g.pick(twdCash.ID, twdBank.ID), int64(50+g.r.IntN(500)))
		e.TagIDs = g.tags()
		return e
	case 1, 2:
		return fxLunch(d, g.pick(jpyCash.ID, jpyBank.ID), int64(100+g.r.IntN(5000))*yen)
	case 3:
		return cardLunch(d, "JPY", int64(100+g.r.IntN(3000))*yen)
	default:
		return rules.Income{Date: d, SubcategoryID: "dividend", PaymentAccountID: jpyBank.ID, Amount: int64(100+g.r.IntN(2000)) * yen, Currency: "JPY", TagIDs: g.tags()}
	}
}

func (g gen) transfer() rules.Entry {
	d := g.date()
	orig := int64(1000+g.r.IntN(20000)) * yen
	switch g.r.IntN(5) {
	case 0, 1:
		return rules.Transfer{Date: d, FromAccountID: g.pick(post.ID, twdCash.ID), ToAccountID: g.pick(jpyCash.ID, jpyBank.ID), Amount: orig / yen / 4, ToAmount: orig}
	case 2:
		from, to := jpyCash.ID, jpyBank.ID
		if g.r.IntN(2) == 0 {
			from, to = to, from
		}
		return rules.Transfer{Date: d, FromAccountID: from, ToAccountID: to, Amount: orig / 4}
	case 3:
		return rules.Transfer{Date: d, FromAccountID: g.pick(jpyCash.ID, jpyBank.ID), ToAccountID: twdBank.ID, Amount: orig / 4, ToAmount: orig / yen / 20}
	default:
		return rules.Transfer{Date: d, FromAccountID: twdCash.ID, ToAccountID: twdBank.ID, Amount: int64(100 + g.r.IntN(1000)), TagIDs: g.tags()}
	}
}

func (g gen) cashCount(account string) rules.Entry {
	if account == "" {
		account = g.pick(twdCash.ID, jpyCash.ID)
	}
	actual := int64(g.r.IntN(3000))
	if account == jpyCash.ID {
		actual *= 10 * yen
	}
	return rules.CashCount{Date: g.date(), PaymentAccountID: account, ActualAmount: actual}
}

func (g gen) openingEntry(account string) rules.OpeningBalance {
	orig := int64(g.r.IntN(3)) * 1000 * yen
	return rules.OpeningBalance{Date: g.date(), PaymentAccountID: account, Amount: orig / yen / 4, OrigAmount: orig}
}

func (g gen) opening(l rules.Ledger) rules.Change {
	account := g.pick(jpyCash.ID, jpyBank.ID)
	e := g.openingEntry(account)
	id := rules.OpeningTxID(account)
	if tx, ok := l.Transaction(id); ok && tx.DeletedAt == nil {
		return rules.EditTransaction{TxID: id, Entry: e, SeenVersion: tx.Version}
	}
	return rules.NewTransaction{TxID: id, Entry: e}
}

func (g gen) entry() rules.Entry {
	switch g.r.IntN(6) {
	case 0, 1:
		return g.transfer()
	case 2:
		return g.cashCount("")
	}
	return g.categorized()
}

func (g gen) change(t *testing.T, l rules.Ledger, n int) rules.Change {
	var live []rules.StoredTransaction
	for _, tx := range l.Transactions() {
		if tx.DeletedAt == nil {
			live = append(live, tx)
		}
	}
	if g.r.IntN(10) == 0 {
		return g.opening(l)
	}
	if len(live) == 0 || g.r.IntN(5) < 3 {
		return rules.NewTransaction{TxID: fmt.Sprintf("tx-%03d", n), Entry: g.entry()}
	}
	target := live[g.r.IntN(len(live))]
	if g.r.IntN(3) == 0 {
		return rules.DeleteTransaction{TxID: target.ID, SeenVersion: target.Version}
	}
	var e rules.Entry
	switch rules.Kind(target.Kind) {
	case rules.KindOpeningBalance:
		old, err := rules.Decode(target)
		if err != nil {
			t.Fatal(err)
		}
		e = g.openingEntry(old.(rules.OpeningBalance).PaymentAccountID)
	case rules.KindTransfer:
		e = g.transfer()
	case rules.KindCashCount:
		old, err := rules.Decode(target)
		if err != nil {
			t.Fatal(err)
		}
		e = g.cashCount(old.(rules.CashCount).PaymentAccountID)
	default:
		e = g.categorized()
	}
	return rules.EditTransaction{TxID: target.ID, Entry: e, SeenVersion: target.Version}
}

func openingDateOf(l rules.Ledger, account string) string {
	if tx, ok := l.Transaction(rules.OpeningTxID(account)); ok && tx.DeletedAt == nil {
		return tx.Date
	}
	return ""
}

func assertCountsMatchBookBalance(t *testing.T, seed uint64, l rules.Ledger) {
	t.Helper()
	type day struct{ account, date string }
	last := map[day]rules.StoredTransaction{}
	for _, tx := range l.Transactions() {
		if tx.DeletedAt != nil || rules.Kind(tx.Kind) != rules.KindCashCount {
			continue
		}
		e, err := rules.Decode(tx)
		if err != nil {
			t.Fatal(err)
		}
		k := day{e.(rules.CashCount).PaymentAccountID, tx.Date}
		if p, ok := last[k]; !ok || p.CreatedAt < tx.CreatedAt || (p.CreatedAt == tx.CreatedAt && p.ID < tx.ID) {
			last[k] = tx
		}
	}
	for k, tx := range last {
		if k.date < openingDateOf(l, k.account) {
			continue
		}
		got, err := l.BookBalance(k.account, k.date, "")
		if err != nil {
			t.Fatal(err)
		}
		if got != *tx.ActualAmount {
			t.Errorf("種子 %d：%s 在 %s 的盤點 %s 實際金額是 %d，帳上餘額是 %d", seed, k.account, k.date, tx.ID, *tx.ActualAmount, got)
		}
	}
}

func assertPoolInvariants(t *testing.T, seed uint64, l rules.Ledger) {
	t.Helper()
	opening := map[string]string{jpyCash.ID: openingDateOf(l, jpyCash.ID), jpyBank.ID: openingDateOf(l, jpyBank.ID)}
	preOpening, inflows := preOpeningTransfers(t, l, opening), inflowSources(l, opening)
	for d := 1; d <= 8; d++ {
		date := fmt.Sprintf("2027-03-%02d", d)
		pool, err := l.FxCost("JPY", date)
		if err != nil {
			t.Fatal(err)
		}
		if pool.Balance < 0 || pool.Cost < 0 {
			t.Errorf("種子 %d：%s 的池是 %+v，不能是負數", seed, date, pool)
		}
		var sum int64
		for _, a := range []string{jpyCash.ID, jpyBank.ID} {
			b, err := l.BookBalance(a, date, "")
			if err != nil {
				t.Fatal(err)
			}
			sum += b
		}
		for _, tx := range l.Transactions() {
			if tx.DeletedAt != nil || !tx.PendingFill || tx.Date > date {
				continue
			}
			var in int64
			jpyLegs := 0
			for _, p := range tx.Postings {
				if p.PaymentAccountID == nil {
					continue
				}
				open, ok := opening[*p.PaymentAccountID]
				if !ok {
					continue
				}
				jpyLegs++
				if tx.Date >= open {
					in += *p.OrigAmount
				}
			}
			if jpyLegs == 1 {
				sum -= max(in, 0)
			}
		}
		waiting := mayWait(preOpening, inflows, date)
		if !poolMatchesSomeWaiting(pool.Balance, sum, waiting) {
			t.Errorf("種子 %d：%s 的池的原幣餘額是 %d，日圓帳戶的加總是 %d，可能還在等待的開帳日之前轉進來的轉帳是 %v", seed, date, pool.Balance, sum, waiting)
		}
	}
}

type dated struct {
	date  string
	orig  int64
	count bool
}

func preOpeningTransfers(t *testing.T, l rules.Ledger, opening map[string]string) []dated {
	t.Helper()
	var out []dated
	for _, tx := range l.Transactions() {
		if tx.DeletedAt != nil || rules.Kind(tx.Kind) != rules.KindTransfer {
			continue
		}
		e, err := rules.Decode(tx)
		if err != nil {
			t.Fatal(err)
		}
		tr := e.(rules.Transfer)
		from, okFrom := opening[tr.FromAccountID]
		to, okTo := opening[tr.ToAccountID]
		if okFrom && okTo && tx.Date < from && tx.Date >= to {
			out = append(out, dated{date: tx.Date, orig: tr.Amount})
		}
	}
	return out
}

func inflowSources(l rules.Ledger, opening map[string]string) []dated {
	var out []dated
	for _, tx := range l.Transactions() {
		if tx.DeletedAt != nil || tx.PendingFill {
			continue
		}
		jpyLegs, in := 0, int64(0)
		for _, p := range tx.Postings {
			if p.PaymentAccountID == nil {
				continue
			}
			open, ok := opening[*p.PaymentAccountID]
			if !ok {
				continue
			}
			jpyLegs++
			if tx.Date >= open && *p.OrigAmount > 0 {
				in += *p.OrigAmount
			}
		}
		if jpyLegs == 1 && in > 0 {
			out = append(out, dated{date: tx.Date, orig: in, count: rules.Kind(tx.Kind) == rules.KindCashCount})
		}
	}
	return out
}

func mayWait(transfers, inflows []dated, date string) []int64 {
	var out []int64
	for _, tr := range transfers {
		if tr.date > date {
			continue
		}
		rewritten := false
		for _, in := range inflows {
			if in.date <= date && (in.date > tr.date || (in.count && in.date == tr.date)) {
				rewritten = true
			}
		}
		if !rewritten {
			out = append(out, tr.orig)
		}
	}
	return out
}

func poolMatchesSomeWaiting(balance, sum int64, waiting []int64) bool {
	for mask := 0; mask < 1<<len(waiting); mask++ {
		s := sum
		for i, o := range waiting {
			if mask&(1<<i) != 0 {
				s -= o
			}
		}
		if balance == max(s, 0) {
			return true
		}
	}
	return false
}

func propertySend(t *testing.T, seed uint64, l rules.Ledger, rates market, changes []rules.Change, at time.Time) (rules.Ledger, bool) {
	t.Helper()
	in := savedAt(rules.AssembleInput{Changes: changes, Now: at, Rates: rules.Rates{Market: rates}, Actor: "iphone"})
	commit, err := l.Assemble(in)
	for range 2 {
		var missing *rules.MissingError
		if !errors.As(err, &missing) {
			break
		}
		in = withUnavailable(in, missing.Items)
		commit, err = l.Assemble(in)
	}
	var input *rules.InputError
	if errors.As(err, &input) {
		return l, false
	}
	if err != nil {
		t.Fatalf("種子 %d：組裝 %+v 失敗：%v", seed, changes, err)
	}
	return l.Apply(commit, l.Version()+1), true
}

func targetOf(c rules.Change) string {
	switch c := c.(type) {
	case rules.NewTransaction:
		return c.TxID
	case rules.EditTransaction:
		return c.TxID
	case rules.DeleteTransaction:
		return c.TxID
	}
	return ""
}

func TestAssembleAndApplyEqualsReplayingTheInputs(t *testing.T) {
	for _, seed := range propertySeeds {
		g := newGen(seed)
		l := propertyLedger(t)
		n, sent := 0, 0
		for i := range 40 {
			var changes []rules.Change
			seen := map[string]bool{}
			for range 1 + g.r.IntN(3) {
				c := g.change(t, l, n)
				n++
				if id := targetOf(c); !seen[id] {
					seen[id] = true
					changes = append(changes, c)
				}
			}
			var ok bool
			if l, ok = propertySend(t, seed, l, propertyRates, changes, fxNow.Add(time.Duration(i)*time.Minute)); ok {
				sent++
				assertPoolInvariants(t, seed, l)
			}
		}
		if sent < 20 {
			t.Fatalf("種子 %d：40 次送出只有 %d 次合規則", seed, sent)
		}
		r, err := rules.Replay(l.Version(), l.Settings(), l.Transactions())
		if err != nil {
			t.Fatalf("種子 %d：重放失敗：%v", seed, err)
		}
		if got := rules.Diff(l, r); len(got) != 0 {
			for _, id := range got {
				a, _ := l.Transaction(id)
				b, _ := r.Transaction(id)
				t.Logf("%s：組裝 %+v\n重放 %+v", id, a, b)
			}
			t.Errorf("種子 %d：組裝再套用和重放的結果不同的交易是 %v", seed, got)
		}
		assertCountsMatchBookBalance(t, seed, l)
	}
}

func TestAddingInAnyOrderGivesTheSameLedger(t *testing.T) {
	for _, seed := range propertySeeds {
		g := newGen(seed)
		var all []rules.NewTransaction
		for i := range 25 {
			all = append(all, rules.NewTransaction{TxID: fmt.Sprintf("tx-%03d", i), Entry: g.entry(), CreatedAt: fxNow.Add(time.Duration(i) * time.Minute)})
		}
		var ledgers []rules.Ledger
		for range 3 {
			l := propertyLedger(t)
			for i, c := range all {
				var ok bool
				if l, ok = propertySend(t, seed, l, everyDayRates, []rules.Change{c}, fxNow.Add(time.Duration(i)*time.Hour)); !ok {
					t.Fatalf("種子 %d：新增 %+v 不合規則", seed, c)
				}
			}
			ledgers = append(ledgers, l)
			g.r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		}
		for i, l := range ledgers[1:] {
			if got := rules.Diff(ledgers[0], l); len(got) != 0 {
				t.Errorf("種子 %d：第 %d 種順序和第 1 種的結果不同的交易是 %v", seed, i+2, got)
			}
		}
		assertCountsMatchBookBalance(t, seed, ledgers[0])
		assertPoolInvariants(t, seed, ledgers[0])
		if len(ledgers[0].Transactions()) != len(all) {
			t.Errorf("種子 %d：記憶體帳本有 %d 筆交易，要 %d 筆", seed, len(ledgers[0].Transactions()), len(all))
		}
	}
}
