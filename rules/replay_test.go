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

// 重放和比對（ADR-0013）：組裝是「改輸入 + 重放 + 比對」，所以逐個組裝再套用的記憶體帳本，
// 必定等於從它的輸入重放的記憶體帳本。

// storedLunch 是記憶體帳本中 1 筆用現金（JPY）付的午餐，分錄是 postings。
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

// jpyPosting 是 1 筆依換匯成本計算的分錄。account 和 subcategory 剛好一個不是空字串。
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

// ledgerWith 是測試的設定、只有交易 tx 的記憶體帳本。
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

// 不依賴狀態的交易只在自己是目標交易時編碼：記憶體帳本中日圓付款的分錄和規則算出的不同（例如規則改版前存的），
// 修改一筆台幣銀行帳戶的支出時，日圓的交易不重放，送出沒有連帶交易。
func TestEditingAStatelessTransactionSendsNoCascade(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500, 50000*yen),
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

// 修改日圓付款時，同幣別的其他交易從輸入重放：存的分錄和規則算出的不同時，它成為連帶交易。
func TestEditingAForeignTransactionReplaysTheCurrency(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500, 50000*yen),
		payLunch("pay", "2027-03-02", 1000*yen),
	)
	stale := storedLunch(jpyPosting("", "lunch", 999, 1000*yen, 99_900_000), jpyPosting(jpyCash.ID, "", -999, -1000*yen, 99_900_000))
	l, err := l.WithTransactions(l.Version(), []rules.StoredTransaction{stale})
	if err != nil {
		t.Fatal(err)
	}
	_, l = fxSend(t, l, nil, rules.EditTransaction{TxID: "pay", Entry: fxLunch("2027-03-02", jpyCash.ID, 2000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "lunch"); got != 290 {
		t.Errorf("連帶交易的台幣金額是 %d，要依換匯成本重放成 290", got)
	}
}

// Replay 只讀輸入：讀到的分錄和交易列的結果欄位不影響重放的結果。
func TestReplayIgnoresTheStoredResults(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500, 50000*yen),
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

// 性質測試的設定：產生器只用標準函式庫和固定的亂數種子，失敗時印出種子。

var propertySeeds = []uint64{1, 2, 3, 5, 8, 13, 21, 34}

// propertyRates 是性質 1 的市場匯率：單數日有日圓的匯率，雙數日取不到（那幾天需要市場匯率的交易成為待補算；
// 已經有金額的交易變成需要匯率時，這次送出失敗，見 propertySend）。
var propertyRates = market{"JPY": {"2027-03-01": 21_000_000, "2027-03-03": 22_000_000, "2027-03-05": 21_340_000, "2027-03-07": 23_000_000}}

// everyDayRates 是性質 2 的市場匯率：每一天都有。取不到匯率時，新增的順序會讓之後的新增因為缺少必要的匯率而失敗。
var everyDayRates = market{"JPY": {"2027-03-01": 21_000_000, "2027-03-02": 21_500_000, "2027-03-03": 22_000_000, "2027-03-04": 21_800_000,
	"2027-03-05": 21_340_000, "2027-03-06": 22_600_000, "2027-03-07": 23_000_000, "2027-03-08": 22_200_000}}

// propertyLedger 是性質測試的空帳本：fxSettings 加上現金盤點用的系統子類別「未記錄的現金支出」。
func propertyLedger(t *testing.T) rules.Ledger {
	t.Helper()
	s := fxSettings()
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	return ledgerOf(t, s)
}

// gen 產生隨機的交易內容和修改。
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

// categorized 是 1 筆支出或收入：台幣、日圓帳戶付款、刷卡付日圓，或日圓收入。
func (g gen) categorized() rules.Entry {
	d := g.date()
	switch g.r.IntN(5) {
	case 0:
		return expense(d, g.pick("lunch", "dinner"), g.pick(twdCash.ID, twdBank.ID), int64(50+g.r.IntN(500)))
	case 1, 2:
		return fxLunch(d, g.pick(jpyCash.ID, jpyBank.ID), int64(100+g.r.IntN(5000))*yen)
	case 3:
		return cardLunch(d, "JPY", int64(100+g.r.IntN(3000))*yen)
	default:
		return rules.Income{Date: d, SubcategoryID: "dividend", PaymentAccountID: jpyBank.ID, Amount: int64(100+g.r.IntN(2000)) * yen, Currency: "JPY"}
	}
}

// transfer 是 1 筆轉帳：台幣換日圓、日圓帳戶之間、日圓換回台幣，或台幣帳戶之間。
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
		return rules.Transfer{Date: d, FromAccountID: twdCash.ID, ToAccountID: twdBank.ID, Amount: int64(100 + g.r.IntN(1000))}
	}
}

// cashCount 是 1 筆現金盤點：account 是空字串時隨機選台幣或日圓的現金帳戶。實際金額可以是 0。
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

// openingEntry 是日圓帳戶 account 的期初餘額：開帳日隨機，原幣可以是 0（台幣成本也是 0）。
func (g gen) openingEntry(account string) rules.OpeningBalance {
	orig := int64(g.r.IntN(3)) * 1000 * yen
	return rules.OpeningBalance{Date: g.date(), PaymentAccountID: account, Amount: orig / yen / 4, OrigAmount: orig}
}

// opening 是之後補記一個日圓帳戶的開帳日：帳戶還沒有期初餘額時新增，有時修改它。
// 開帳日晚於帳戶上已經有的交易時，那些交易不算進池（例如轉出帳戶早於開帳日的同幣別轉帳）。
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

// change 是 l 上的 1 個隨機修改：新增、修改或刪除。修改的內容和原本的種類相同（轉帳改成轉帳，支出和收入互改，
// 現金盤點改成同一個帳戶的現金盤點）。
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

// openingDateOf 是付款帳戶 account 的開帳日：沒有期初餘額（或已刪除）時是空字串。
func openingDateOf(l rules.Ledger, account string) string {
	if tx, ok := l.Transaction(rules.OpeningTxID(account)); ok && tx.DeletedAt == nil {
		return tx.Date
	}
	return ""
}

// assertCountsMatchBookBalance 檢查盤點的性質：每個現金帳戶每個盤點日的最後一筆盤點（依建立時間，再依 id），
// 實際金額等於那天結束時的帳上餘額。用帳上餘額檢查，不用帳戶餘額（ADR-0009）。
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
		// 帳上餘額只算開帳日當天和之後的分錄：早於開帳日的盤點不比。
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

// assertPoolInvariants 檢查日圓的池在每一天結束時的不變式（ADR-0011）：原幣餘額和台幣成本不是負數；
// 原幣餘額等於日圓帳戶的原幣餘額加總，加總是負數時池是 0。例外：
//   - 待補算的外幣流入（收入、盤點多出來的差額）還沒進池：從加總扣掉。
//   - 開帳日之前轉進來的同幣別轉帳等流入補足時還沒進池，改寫後才進池。之後有流入來源的這種轉帳一定已經進池；
//     沒有的可能還在等待，所以從加總扣掉其中某幾筆後要相等（見 mayWait）。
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
				// 早於帳戶開帳日的分錄不在帳上餘額裡，不用扣。
				if tx.Date >= open {
					in += *p.OrigAmount
				}
			}
			// 日圓帳戶之間的轉帳不是外幣流入：開帳日之前轉進來的轉帳由 mayWait 處理。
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

// dated 是一筆交易的交易日和原幣。count：是現金盤點（在當天最後才算）。
type dated struct {
	date  string
	orig  int64
	count bool
}

// preOpeningTransfers 是轉出帳戶早於開帳日、轉入帳戶不早於開帳日的日圓帳戶之間的轉帳。opening 是帳戶 → 開帳日（沒有時是空字串）。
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

// inflowSources 是不是待補算的流入來源：期初餘額、兌換、外幣收入、盤點多出來的差額。
// 認法：日圓帳戶上、不早於開帳日、原幣是正的分錄。日圓帳戶之間的轉帳不算。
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

// mayWait 是 date 結束時可能還在等流入改寫的開帳日之前轉進來的轉帳：交易日不晚於 date，
// 而且它之後到 date 結束都沒有流入來源（較晚的日子的，或同一天的盤點多出來的差額：盤點在當天最後算）。
// 之後有流入來源的轉帳一定已經進池。沒有的可能依換匯成本進了池，也可能還在等待。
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

// poolMatchesSomeWaiting：池的原幣餘額 balance 等於 max(加總 − 某幾筆等待中的轉帳的原幣, 0)。哪幾筆在等待，要照重放的順序算，
// 所以試每一種組合。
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

// propertySend 在 l 上組裝 changes（1 次送出，呼叫方的匯率是 rates，其他的回報取不到）並套用。
// 輸入不合規則、或必要的市場匯率取不到時不套用，回傳原本的記憶體帳本和 false。
func propertySend(t *testing.T, seed uint64, l rules.Ledger, rates market, changes []rules.Change, at time.Time) (rules.Ledger, bool) {
	t.Helper()
	in := savedAt(rules.AssembleInput{Changes: changes, Now: at, Rates: rules.Rates{Market: rates}, Actor: "iphone"})
	commit, err := l.Assemble(in)
	// 可省略的項目在第 2 輪，必要的在第 3 輪：每一輪都回報取不到。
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

// targetOf 是修改的交易的 id。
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

// 性質 1：對任意一串修改逐個組裝再套用，最後的記憶體帳本等於從它的輸入重放的記憶體帳本。
// 每次送出有 1 到 3 個修改：同一次送出的多個修改逐個檢查，最後只重放 1 次。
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
		// 大部分的送出要合規則，性質才有意義。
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

// 性質 2：只有新增時，任意順序得到相同的記憶體帳本。建立時間固定跟著交易（CreatedAt），每筆新交易自己 1 個送出，送出的時間不影響結果。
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
