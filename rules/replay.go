package rules

import (
	"fmt"
	"maps"
	"slices"
	"sort"
)

// 重放（ADR-0013）：依順序把每筆交易的輸入和當時的狀態交給編碼（build），得到交易列的結果欄位、分錄和「待補算」。
// 重放是 1 次依順序的走訪，同時維護每個幣別的池（換匯成本）和每個現金帳戶的帳上餘額。重放只呼叫編碼：
// 檢查（封存、開帳日）只對這次的修改執行，歷史交易不會因為後來封存的子類別而重放失敗。
//
// 組裝是「改輸入 + 重放 + 比對」：把修改放進記憶體帳本的輸入，重放受影響的範圍，和原本的結果比對，結果不同的交易是連帶交易。
// 新增和重算走同一段編碼，所以逐個組裝再套用的記憶體帳本等於從輸入重放的記憶體帳本。
//
// 重放只算交易列的結果欄位、分錄和「待補算」。稽核紀錄、交易的版本和 updated_at、設定、店家和品項的偏好不產生，也不比對。

// fxPool 是重放中一個幣別的池，和還沒補足的流出（依重放的順序，最早的在前）。
// 池的原幣餘額大於 0 時沒有未補足：未補足只在池用完時產生，之後的流入來源先補足它，剩下的才加進池。
// waiting 是等流入補足的同幣別轉帳（outflow.waits）。
type fxPool struct {
	fxState
	shortfalls, waiting []*outflow
}

// walkState 是重放走到某筆交易時的狀態。
type walkState struct {
	// pools 是幣別 → 池：這個幣別外幣帳戶上、開帳日當天和之後的流入和流出。
	pools map[string]*fxPool
	// books 是現金帳戶 → 帳上餘額（帳戶的幣別，外幣是百分之一單位），只算開帳日當天和之後的分錄（ADR-0009）。
	books map[string]int64
	// openings 是付款帳戶 → 開帳日（期初餘額的交易日）。沒有期初餘額的帳戶不在其中。
	openings map[string]string
	// 下面的欄位記這筆交易的編碼讀了什麼、記下了什麼，每筆交易開始時清空。
	// readCurrencies 和 readAccounts 是讀過的池和帳上餘額：讀過的都在重放的範圍內時，這筆交易的結果才採用重放的。
	readCurrencies, readAccounts map[string]bool
	// beforeOpening 是依換匯成本計算、早於開帳日的外幣帳戶的開帳日：目標交易有它時是輸入錯誤。
	beforeOpening string
	// out 和 in 是這筆交易的流出和流入來源：這筆交易的編碼定案後才套用到池（flow）。
	out *outflow
	in  *inflow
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

// flow 把這筆交易的流出或流入來源套用到池：
//   - 流出：池付掉夠付的部分；未補足排進佇列，不加進池。
//   - 流入來源：先補足最早的未補足，被補足的部分的台幣金額依原幣分攤這筆流入的台幣金額，剩下的加進池。
//     最後一部分拿剩下的台幣金額：流入的台幣金額 = 補足的部分 + 加進池的部分。
//   - 等流入補足的同幣別轉帳：不進出池。下一筆流入來源用它的匯率（台幣金額 ÷ 原幣）改寫轉帳，不消耗它的原幣。
//     轉出帳戶早於開帳日的轉帳（outflow.enters）改寫後是流入來源，在那筆流入之前進池。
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
			// 開帳日之前轉進來的轉帳改寫後是流入來源，在這筆流入之前算。
			if w.enters {
				p.receive(w.orig, w.filled)
			}
		}
		p.waiting = nil
		p.receive(in.orig, in.home)
	}
}

// receive 是池收到一筆流入來源（原幣 orig、台幣金額 home）：先補足最早的未補足，被補足的部分的台幣金額依原幣分攤 home，
// 剩下的加進池。最後一部分拿剩下的台幣金額：home = 補足的部分 + 加進池的部分。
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

// add 把一筆交易的分錄加進現金帳戶的帳上餘額。早於帳戶開帳日的分錄不算。池由 flow 維護。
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

// pool 是幣別 currency 在這筆交易之前的池。檢查時（沒有狀態）是空的池。
func (u usable) pool(currency string) fxState {
	if u.state == nil {
		return fxState{}
	}
	u.state.readCurrencies[currency] = true
	return u.state.poolOf(currency).fxState
}

// book 是現金帳戶 accountID 在這筆交易之前的帳上餘額。檢查時（沒有狀態）是 0。
func (u usable) book(accountID string) int64 {
	if u.state == nil {
		return 0
	}
	u.state.readAccounts[accountID] = true
	return u.state.books[accountID]
}

// counted：外幣帳戶 accountID 上、交易日 date 的分錄算進池：不早於帳戶的開帳日。
// 早於開帳日時記下開帳日：目標交易不能早於外幣帳戶的開帳日（開帳日之前的交易不算換匯成本，算不出台幣金額）。
func (u usable) counted(accountID, date string) bool {
	if !u.inPool(accountID, date) {
		u.state.beforeOpening = u.state.openings[accountID]
		return false
	}
	return true
}

// inPool 和 counted 相同，但不記下開帳日，所以目標交易早於開帳日時不擋：台幣換外幣的兌換用它。
func (u usable) inPool(accountID, date string) bool {
	return u.state == nil || date >= u.state.openings[accountID]
}

// spend 是外幣帳戶付出原幣 orig（正數）的分錄：池夠付的部分用換匯成本，不夠的部分是未補足，用交易日的市場匯率估算。
// set 依台幣金額改寫 postings。counted 是 false（早於帳戶的開帳日）時不進出池。
// 之後的流入來源補足未補足時，重放走完後再改寫一次（walked.settle）。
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

// receive 是外幣帳戶收到原幣 orig（正數）、用交易日的市場匯率的流入來源（外幣收入、現金盤點多出來的差額）的分錄。
// 台幣金額是最終值，不是估算。沒有市場匯率時台幣金額先記 0、是待補算，不進池，也不補足別的交易。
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

// addInflow 記下台幣金額固定的流入來源（期初餘額、台幣換外幣的兌換）：原幣 orig、台幣金額 home。
// 開帳日之前轉進來的同幣別轉帳依換匯成本進池時也用它（見 buildTransfer）。
func (u usable) addInflow(currency string, orig, home int64) {
	if u.state != nil && orig > 0 {
		u.state.in = &inflow{currency: currency, orig: orig, home: home}
	}
}

// moved 是同幣別帳戶之間的轉帳原幣 orig（帶正負號）的台幣金額：池有原幣餘額時用換匯成本，
// 沒有時用交易日的市場匯率，標成估算。不進出池。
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

// await 是池沒有原幣餘額時的同幣別轉帳 orig（正數）：用市場匯率估算，等下一筆流入來源改寫（outflow.waits）。
// enters 是轉出帳戶早於開帳日、只有轉入那邊算進池的轉帳：改寫後進池（outflow.enters）。postings 是 [轉入, 轉出]。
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

// atRate 是原幣 orig（帶正負號）依市場匯率 rate 的台幣金額 round(|原幣| × 匯率 ÷ 10^10) 和它的 fx_rate，不標成估算。
func atRate(orig, rate int64) fxValue {
	amount := mulDivSigned(orig, rate, estimateDivisor)
	return fxValue{amount: amount, rate: rateOf(amount, orig)}
}

// replayTx 是重放的 1 筆交易。
type replayTx struct {
	row   TransactionRow
	entry Entry
	// adopt：結果採用重放的。目標交易、補算的交易一律採用；其他交易只在編碼讀過狀態、而且讀過的都在範圍內時採用。
	adopt bool
	// target：這次修改的交易（新增、修改）：早於外幣帳戶開帳日時是輸入錯誤。
	target bool
	// rate 是編碼用的市場匯率：輸入裡的，或補算、新交易時呼叫方帶的。
	rate *int64
	// requireRate：金額需要市場匯率、rate 是 nil 時，改用呼叫方帶的（必要的項目，見 market_rate.go）。
	// 原本是待補算的交易、新交易和改了交易日或幣別的交易不要求：它們維持待補算。
	requireRate bool
}

// walked 是重放的 1 筆結果。
type walked struct {
	id string
	b  built
	// adopt、requireRate 和 entry 照 replayTx。out 是這筆交易的流出：重放走完後依補足的結果結算（settle）。
	adopt, requireRate bool
	entry              Entry
	out                *outflow
}

// settle 結算流出：依最後的未補足改寫分錄和「待補算」。還有未補足、需要市場匯率、輸入裡沒有，而且這筆交易要求必要的匯率時，
// 用呼叫方帶的，寫進它的輸入；沒有帶時記成缺少。未補足的估算不進池，所以補上匯率不影響別的交易。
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

// scope 是重放的範圍：組裝只重放目標交易碰到的幣別和現金帳戶。nil 是全部。
type scope struct {
	currencies, accounts map[string]bool
}

// covers：這筆交易的編碼讀過的池和帳上餘額都在範圍內。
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

// walk 依順序重放 txs，回傳採用的結果（依重放的順序）和走完後的狀態。順序是交易日；同一天先算流入來源（期初餘額最先），
// 再算其他交易，最後算現金盤點（帳上餘額算到當天結束）；同一組裡依建立時間，再依 id（ADR-0011）。
// 採用的交易需要呼叫方帶的市場匯率（ask）、呼叫方沒有帶時，走完後回傳 *MissingError（第 3 輪，必要的項目）；
// 呼叫方回報取不到時，回傳 CodeMarketRateUnavailable 的 *InputError。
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
		// 不依賴狀態的交易只在自己是目標交易時採用：規則改版後的送出不會產生大量連帶交易。
		stateful := len(state.readCurrencies)+len(state.readAccounts) > 0
		adopt := tx.adopt || (stateful && sc.covers(state))
		// 流出的市場匯率在走完後結算：之後的流入來源可能補足它。
		if adopt && b.pending && tx.requireRate && state.out == nil {
			// 已經有金額的交易現在需要市場匯率、輸入裡沒有：用呼叫方帶的，寫進它的輸入。不得把金額改成 0。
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

// dayRank 是同一天的順序：流入來源最先（期初餘額在其他流入來源之前），再來是其他交易，現金盤點最後。
// 現金盤點多出來的差額也是流入來源，但在當天最後才算：差額的正負在當天的交易都算完後才知道。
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

// openingsOf 是 entries 中每個付款帳戶的開帳日：期初餘額的交易日。
func openingsOf(entries map[string]Entry) map[string]string {
	openings := map[string]string{}
	for _, e := range entries {
		if o, ok := e.(OpeningBalance); ok {
			openings[o.PaymentAccountID] = o.Date
		}
	}
	return openings
}

// Replay 從設定 s 和全部交易 txs 的輸入重算記憶體帳本（重放）：每個幣別和付款帳戶都是完整的，帳本版本號是 version。
// txs 是全部的交易，包含已刪除的。每筆只讀 id、輸入、建立／修改／刪除時間和版本；交易列的結果欄位、分錄和「待補算」重算。
// 已刪除的交易照原樣放進去，不重放。市場匯率只用輸入裡的：需要、輸入裡沒有的交易是待補算。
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

// stored 是編碼的結果放進記憶體帳本的樣子：和 Apply 放進去的相同。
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

// Diff 比對 2 個記憶體帳本的結果，回傳結果不同的交易的 id，依 id 排序。
// 比對的範圍是交易列的結果欄位（kind、date、item、merchant_id、note、payment_method、actual_amount）、「待補算」和分錄。
// 分錄依順序比 fx_rate 以外的全部欄位：付款帳戶、子類別、台幣金額、原幣幣別、原幣金額、估算標記。分錄的數目不同就是不同。
// fx_rate 只給畫面顯示，不比。只在一邊的交易、只在一邊刪除的交易是不同；兩邊都刪除的交易不比。
// 輸入、建立和修改時間、版本不比：組裝、性質測試和重算比對都只看結果。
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

// sameResult：2 筆交易的結果相同（見 Diff）。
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

// accountsByID 是設定 s 的付款帳戶，依 id。
func accountsByID(s Settings) map[string]PaymentAccount {
	out := map[string]PaymentAccount{}
	for _, a := range s.PaymentAccounts {
		out[a.ID] = a
	}
	return out
}
