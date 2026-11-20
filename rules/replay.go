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

// walkState 是重放走到某筆交易時的狀態。
type walkState struct {
	// pools 是幣別 → 池：這個幣別外幣帳戶上、開帳日當天和之後的分錄的原幣餘額和台幣成本。
	pools map[string]fxState
	// books 是現金帳戶 → 帳上餘額（帳戶的幣別，外幣是百分之一單位），只算開帳日當天和之後的分錄（ADR-0009）。
	books map[string]int64
	// openings 是付款帳戶 → 開帳日（期初餘額的交易日）。沒有期初餘額的帳戶不在其中。
	openings map[string]string
	// 下面 3 個欄位記這筆交易的編碼讀了什麼，每筆交易開始時清空。
	// readCurrencies 和 readAccounts 是讀過的池和帳上餘額：讀過的都在重放的範圍內時，這筆交易的結果才採用重放的。
	readCurrencies, readAccounts map[string]bool
	// beforeOpening 是依換匯成本計算、早於開帳日的外幣帳戶的開帳日：目標交易有它時是輸入錯誤。
	beforeOpening string
}

func newWalkState(openings map[string]string) *walkState {
	return &walkState{pools: map[string]fxState{}, books: map[string]int64{}, openings: openings}
}

func (s *walkState) reset() {
	s.readCurrencies, s.readAccounts, s.beforeOpening = map[string]bool{}, map[string]bool{}, ""
}

// add 把一筆交易的分錄加進狀態：記在外幣帳戶上的加進那個幣別的池，記在現金帳戶上的加進帳上餘額。早於帳戶開帳日的分錄不算。
func (s *walkState) add(date string, postings []PostingRow, accounts map[string]PaymentAccount) {
	for _, p := range postings {
		if p.PaymentAccountID == nil {
			continue
		}
		a := accounts[*p.PaymentAccountID]
		if date < s.openings[a.ID] {
			continue
		}
		side := sideOf(p.OrigAmount, p.Amount)
		if a.Currency != HomeCurrency {
			pool := s.pools[a.Currency]
			pool.balance += side
			pool.cost += p.Amount
			s.pools[a.Currency] = pool
		}
		if a.IsCash {
			s.books[a.ID] += side
		}
	}
}

// pool 是幣別 currency 在這筆交易之前的池。檢查時（沒有狀態）是空的池。
func (u usable) pool(currency string) fxState {
	if u.state == nil {
		return fxState{}
	}
	u.state.readCurrencies[currency] = true
	return u.state.pools[currency]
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
	if u.state == nil {
		return true
	}
	if opening := u.state.openings[accountID]; date < opening {
		u.state.beforeOpening = opening
		return false
	}
	return true
}

// valued 是原幣 orig（百分之一單位，流入為正）在交易日 date 依幣別 currency 的換匯成本換算的台幣金額，見 valuedAt。
func (u usable) valued(currency, date string, orig int64) fxValue {
	return valuedAt(orig, u.pool(currency), u.market)
}

// valuedPair 把 2 筆原幣的分錄（Amount 是帶正負號的原幣金額）改成依換匯成本計算的分錄：
// 第 leg 筆（外幣帳戶上的那筆）依換匯成本換算，另一筆是它的相反數，加總為 0。兩筆都記原幣金額、匯率和估算標記。
func (u usable) valuedPair(currency, date string, postings []PostingRow, leg int) []PostingRow {
	postings = atFxCost(currency, postings)
	v := u.valued(currency, date, *postings[leg].OrigAmount)
	for i := range postings {
		amount := v.amount
		if i != leg {
			amount = -amount
		}
		postings[i].Amount, postings[i].FxRate, postings[i].IsEstimate = amount, v.rate, v.estimate
	}
	return postings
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
	// ask：金額需要市場匯率、rate 是 nil 時，改用呼叫方帶的（必要的項目，見 market_rate.go）。
	// 原本是待補算的交易、新交易和改了交易日或幣別的交易不問：它們維持待補算。
	ask bool
}

// walked 是重放採用的 1 筆結果，依重放的順序。
type walked struct {
	id string
	b  built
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

// walk 依順序重放 txs，回傳採用的結果（依重放的順序）。順序是交易日；同一天期初餘額最先，現金盤點最後（帳上餘額算到當天結束），
// 其餘依建立時間，再依 id。
// 採用的交易需要呼叫方帶的市場匯率（ask）、呼叫方沒有帶時，走完後回傳 *MissingError（第 3 輪，必要的項目）；
// 呼叫方回報取不到時，回傳 CodeMarketRateUnavailable 的 *InputError。
func walk(txs []replayTx, s Settings, rates Rates, openings map[string]string, sc *scope) ([]walked, error) {
	sort.SliceStable(txs, func(i, j int) bool {
		a, b := txs[i].row, txs[j].row
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if ra, rb := dayRank(Kind(a.Kind)), dayRank(Kind(b.Kind)); ra != rb {
			return ra < rb
		}
		if a.CreatedAt != b.CreatedAt {
			return a.CreatedAt < b.CreatedAt
		}
		return a.ID < b.ID
	})
	accounts := accountsByID(s)
	state := newWalkState(openings)
	var out []walked
	need := &missing{}
	var unavailable []RateDay
	for _, tx := range txs {
		state.reset()
		u := usable{Settings: s, rate: tx.rate, state: state}
		b, err := build(tx.entry, u)
		if err != nil {
			return nil, fmt.Errorf("重放交易 %s：%w", tx.row.ID, err)
		}
		if tx.target && state.beforeOpening != "" {
			return nil, inputError(CodeBeforeOpeningDate, fmt.Sprintf("這個外幣帳戶的開帳日是 %s，交易日不能比它早", state.beforeOpening))
		}
		// 不依賴狀態的交易只在自己是目標交易時採用：規則改版後的送出不會產生大量連帶交易。
		stateful := len(state.readCurrencies)+len(state.readAccounts) > 0
		if tx.adopt || (stateful && sc.covers(state)) {
			if b.pending && tx.ask {
				// 已經有金額的交易現在需要市場匯率、輸入裡沒有：用呼叫方帶的，寫進它的輸入。不得把金額改成 0。
				day, _ := marketDayOf(tx.entry, accounts)
				switch rate := rates.lookup(day); {
				case rate != nil:
					state.reset()
					u.rate = rate
					if b, err = build(tx.entry, u); err != nil {
						return nil, fmt.Errorf("重放交易 %s：%w", tx.row.ID, err)
					}
				case rates.unavailable(day):
					if !slices.Contains(unavailable, day) {
						unavailable = append(unavailable, day)
					}
				default:
					need.rate(day, true)
				}
			}
			out = append(out, walked{tx.row.ID, b})
		}
		state.add(tx.row.Date, b.postings, accounts)
	}
	if len(unavailable) > 0 {
		return nil, rateUnavailable(unavailable)
	}
	if err := need.err(); err != nil {
		return nil, err
	}
	return out, nil
}

// dayRank 是同一天的順序：期初餘額最先，現金盤點最後。
func dayRank(k Kind) int {
	switch k {
	case KindOpeningBalance:
		return 0
	case KindCashCount:
		return 2
	}
	return 1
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
	results, err := walk(all, s, Rates{}, openingsOf(entries), nil)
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
