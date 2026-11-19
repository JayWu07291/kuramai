package rules

import (
	"fmt"
	"math"
	"sort"
	"strconv"
)

// 換匯成本（GLOSSARY「換匯成本」、ADR-0007）：同一個幣別的所有外幣帳戶合起來算一個移動加權平均，
// 依交易日、同一天依建立時間的順序，從這個幣別的第一筆外幣交易開始重算。移植自 worker/src/fx-cost.ts。
//
// 外幣金額（orig_amount、外幣交易的 Amount）一律是百分之一單位：50,000 日圓是 5,000,000，10.5 美元是 1,050。

// FxGainLossID 是系統子類別「匯兌損益」的 id（ADR-0006），由 api/migrations 的預設子類別建立。
const FxGainLossID = "fx-gain-loss"

// reasonFxCost 是連帶交易的稽核紀錄的原因：使用者沒有改它，換匯成本重算後它的台幣金額或估算標記變了。
const reasonFxCost = "換匯成本重算"

// fxValue 是一筆依換匯成本計算的分錄算出的台幣金額（流入為正）、用的匯率和是不是改用市場匯率估算的。
// rate 是 nil 表示沒有市場匯率，台幣金額先記 0，由估算金額的補算（FillEstimate）補上。
type fxValue struct {
	amount   int64
	rate     *float64
	estimate bool
}

// fxState 是某筆交易之前這個幣別的原幣餘額（百分之一單位）和台幣成本。
type fxState struct{ balance, cost int64 }

// rate 是換匯成本：台幣成本 ÷ 原幣餘額。原幣餘額或台幣成本不是正的時沒有換匯成本。
func (s fxState) rate() (float64, bool) {
	if s.balance <= 0 || s.cost <= 0 {
		return 0, false
	}
	return rateOf(s.cost, s.balance), true
}

// rateOf 是 home 台幣換 orig（百分之一單位）外幣的匯率：1 單位外幣的台幣。
func rateOf(home, orig int64) float64 {
	return float64(home) / (float64(orig) / 100)
}

// estimate 是 orig（百分之一單位）乘上匯率，四捨五入成整數台幣。
// 依絕對值進位再補回正負號，分錄的正負兩邊才會一樣大；先消掉浮點誤差，1624.5 才不會變成 1624.4999…。
func estimate(orig int64, rate float64) int64 {
	exact, _ := strconv.ParseFloat(strconv.FormatFloat(math.Abs(float64(orig))/100*rate, 'f', 6, 64), 64)
	rounded := int64(jsRound(exact))
	if orig < 0 {
		return -rounded
	}
	return rounded
}

// fxTx 是重算裡的一筆交易：它的全部分錄，和其中記在這個幣別外幣帳戶上的分錄（外幣分錄）。
type fxTx struct {
	id, kind, date, createdAt string
	postings                  []*PostingRow
	legs                      []int
}

// valuedAt 是一筆依換匯成本計算的分錄的台幣金額。orig 是外幣帳戶那一邊的原幣金額，流入為正。
//   - 有換匯成本、原幣餘額也夠付時，用這筆交易之前的換匯成本；流入（收入、同幣別的轉帳）有換匯成本就用。
//   - 剛好用完時直接扣掉剩下的台幣成本，才不會留下進位的零頭。
//   - 否則改用交易日的市場匯率估算；沒有市場匯率時台幣金額先記 0。
func valuedAt(orig int64, s fxState, market func() (float64, bool)) fxValue {
	if rate, ok := s.rate(); ok && -orig <= s.balance {
		if -orig == s.balance {
			return fxValue{amount: -s.cost, rate: &rate}
		}
		return fxValue{amount: estimate(orig, rate), rate: &rate}
	}
	if rate, ok := market(); ok {
		return fxValue{amount: estimate(orig, rate), rate: &rate, estimate: true}
	}
	return fxValue{estimate: true}
}

// revalue 依序走過一個幣別的交易，把依換匯成本計算的分錄改成算出的台幣金額、匯率和估算標記：
//   - 2 筆外幣分錄：同幣別外幣帳戶之間的轉帳，轉過去的原幣換算成台幣，原幣總額和台幣成本都不變。
//   - 原幣流入的轉帳（台幣換外幣的兌換）：台幣金額固定，是換匯成本的來源。
//   - 其他（付款、收入、換回台幣的兌換）：外幣分錄依換匯成本計算，吸收差額的分錄跟著改，分錄加總仍為 0。
func revalue(currency string, txs []*fxTx, rates Rates) {
	sort.Slice(txs, func(i, j int) bool {
		a, b := txs[i], txs[j]
		if a.date != b.date {
			return a.date < b.date
		}
		// 期初餘額排在開帳日當天的最前面：開帳日當天的錢包裡就是期初的原幣。
		if oa, ob := Kind(a.kind) == KindOpeningBalance, Kind(b.kind) == KindOpeningBalance; oa != ob {
			return oa
		}
		if a.createdAt != b.createdAt {
			return a.createdAt < b.createdAt
		}
		return a.id < b.id
	})
	var s fxState
	for _, tx := range txs {
		market := func() (float64, bool) {
			rate, ok := rates.Market[currency][tx.date]
			return rate, ok
		}
		if len(tx.legs) == 2 {
			moved := max(origOf(tx.postings[tx.legs[0]]), origOf(tx.postings[tx.legs[1]]))
			v := valuedAt(moved, s, market)
			for _, i := range tx.legs {
				p := tx.postings[i]
				amount := v.amount
				if origOf(p) < 0 {
					amount = -amount
				}
				priced(p, amount, v)
			}
			continue
		}
		leg := tx.postings[tx.legs[0]]
		orig := origOf(leg)
		if fixedLeg(Kind(tx.kind), orig) {
			s.balance += orig
			s.cost += leg.Amount
			continue
		}
		v := valuedAt(orig, s, market)
		priced(leg, v.amount, v)
		plug := plugOf(tx)
		var rest int64
		for i, p := range tx.postings {
			if i != plug {
				rest += p.Amount
			}
		}
		if p := tx.postings[plug]; p.OrigCurrency != nil {
			priced(p, -rest, v)
		} else {
			p.Amount = -rest
		}
		s.balance += orig
		s.cost += v.amount
	}
}

// fixedLeg：只有 1 筆外幣分錄的交易中，台幣金額固定、是換匯成本來源的那一種：期初餘額，和原幣流入的轉帳（台幣換外幣的兌換）。
func fixedLeg(kind Kind, orig int64) bool {
	return kind == KindOpeningBalance || (kind == KindTransfer && orig > 0)
}

func origOf(p *PostingRow) int64 {
	if p.OrigAmount == nil {
		return 0
	}
	return *p.OrigAmount
}

func priced(p *PostingRow, amount int64, v fxValue) {
	p.Amount, p.FxRate, p.IsEstimate = amount, v.rate, v.estimate
}

// plugOf 是只有 1 筆外幣分錄時吸收差額的分錄：子類別（支出、收入的子類別，換回台幣的匯兌損益），沒有時是另一個付款帳戶。
func plugOf(tx *fxTx) int {
	other := -1
	for i, p := range tx.postings {
		if i == tx.legs[0] {
			continue
		}
		if p.SubcategoryID != nil {
			return i
		}
		if other < 0 {
			other = i
		}
	}
	return other
}

// fxPass 是一次送出的換匯成本重算。
type fxPass struct {
	commit   *Commit
	need     *missing
	settings Settings
	ledger   Ledger
	rates    Rates
	audit    audit
	// fills 是要補算、記在外幣帳戶上的估算（FillEstimate）：它們結果變了時，稽核紀錄的原因是補算。
	fills map[string]bool
}

// cascaded 是一筆連帶交易：讀取時的內容和重算後的分錄。
type cascaded struct {
	before StoredTransaction
	tx     *fxTx
}

// run 重算目標交易送出前和送出後碰到的每個幣別：目標交易的外幣分錄直接填入算出的台幣金額，
// 回傳結果變了的其他交易（連帶交易）。連帶交易由 add 放進送出：放進去會擴充 Rows.Postings，
// 所以全部幣別算完才放，指向目標交易分錄的指標才不會失效。
func (f fxPass) run(befores []StoredTransaction) ([]cascaded, error) {
	currencyOf := map[string]string{}
	for _, a := range f.settings.PaymentAccounts {
		currencyOf[a.ID] = a.Currency
	}
	foreign := func(p *string) string {
		if p == nil {
			return ""
		}
		if c := currencyOf[*p]; c != HomeCurrency {
			return c
		}
		return ""
	}
	currencies := map[string]bool{}
	for _, b := range befores {
		for _, p := range b.Postings {
			if c := foreign(p.PaymentAccountID); c != "" {
				currencies[c] = true
			}
		}
	}
	// 目標交易送出後的分錄，依交易分開。
	targetPostings := map[string][]*PostingRow{}
	for i := range f.commit.Rows.Postings {
		p := &f.commit.Rows.Postings[i]
		targetPostings[p.TxID] = append(targetPostings[p.TxID], p)
		if c := foreign(p.PaymentAccountID); c != "" {
			currencies[c] = true
		}
	}
	// 第 2 輪的「缺少」：目標交易送出前或送出後碰到的幣別和現金帳戶，記憶體帳本要有它們的完整交易。
	// 組裝中現金盤點的帳上餘額已經記下的帳戶也在 f.need 裡，一起回報。
	cash := map[string]bool{}
	for _, a := range f.settings.PaymentAccounts {
		cash[a.ID] = a.IsCash
	}
	touch := func(p *string) {
		if p != nil && cash[*p] && !f.ledger.accounts[*p] {
			f.need.account(*p)
		}
	}
	for _, b := range befores {
		for _, p := range b.Postings {
			touch(p.PaymentAccountID)
		}
	}
	for _, p := range f.commit.Rows.Postings {
		touch(p.PaymentAccountID)
	}
	for c := range currencies {
		if !f.ledger.currencies[c] {
			f.need.currency(c)
		}
	}
	if err := f.need.err(); err != nil {
		return nil, err
	}
	targets := map[string]bool{}
	for _, t := range f.commit.Rows.Transactions {
		targets[t.ID] = true
	}
	openings := f.openingDates(targets, targetPostings)
	if err := checkOpeningDates(f.commit.Rows.Transactions, targetPostings, openings, foreign); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(currencies))
	for c := range currencies {
		names = append(names, c)
	}
	sort.Strings(names)
	var cascades []cascaded
	for _, currency := range names {
		stored := f.ledger.onCurrency(currency, currencyOf)
		var txs []*fxTx
		// add 把有外幣分錄記在這個幣別的交易放進重算。早於帳戶開帳日的那一邊不算：開帳日之前的舊交易不重算，
		// 同幣別的轉帳只剩一邊時當成一般的流出或流入（例如轉入帳戶之後才設的開帳日晚於轉帳，轉過去的錢已經算在它的期初餘額裡）。
		add := func(t TransactionRow, ps []*PostingRow) bool {
			var legs []int
			for i, p := range ps {
				if foreign(p.PaymentAccountID) == currency && t.Date >= openings[*p.PaymentAccountID] {
					legs = append(legs, i)
				}
			}
			if len(legs) > 0 {
				txs = append(txs, &fxTx{id: t.ID, kind: t.Kind, date: t.Date, createdAt: t.CreatedAt, postings: ps, legs: legs})
			}
			return len(legs) > 0
		}
		for _, t := range f.commit.Rows.Transactions {
			if t.DeletedAt == nil {
				add(t, targetPostings[t.ID])
			}
		}
		others := map[string]StoredTransaction{}
		for _, t := range stored {
			if targets[t.ID] || t.DeletedAt != nil {
				continue
			}
			if add(t.TransactionRow, t.postingRows()) {
				others[t.ID] = t
			}
		}
		revalue(currency, txs, f.rates)
		for _, tx := range txs {
			before, ok := others[tx.id]
			if !ok || !changed(before.Postings, tx.postings) {
				continue
			}
			cascades = append(cascades, cascaded{before, tx})
		}
	}
	return cascades, nil
}

// openingDates 是每個外幣帳戶的開帳日（期初餘額的交易日）：這次送出的期初餘額，其餘取自記憶體帳本。
func (f fxPass) openingDates(targets map[string]bool, targetPostings map[string][]*PostingRow) map[string]string {
	openings := map[string]string{}
	for _, t := range f.commit.Rows.Transactions {
		if Kind(t.Kind) != KindOpeningBalance || t.DeletedAt != nil {
			continue
		}
		for _, p := range targetPostings[t.ID] {
			if p.PaymentAccountID != nil {
				openings[*p.PaymentAccountID] = t.Date
			}
		}
	}
	for _, t := range f.ledger.live() {
		if Kind(t.Kind) != KindOpeningBalance || targets[t.ID] {
			continue
		}
		for _, p := range t.Postings {
			if p.PaymentAccountID != nil {
				openings[*p.PaymentAccountID] = t.Date
			}
		}
	}
	return openings
}

// checkOpeningDates 擋下早於外幣帳戶開帳日、依換匯成本計算的交易：開帳日之前的交易不算換匯成本，算不出台幣金額。
// 期初餘額和台幣換外幣的兌換台幣金額固定，不受影響。
func checkOpeningDates(txs []TransactionRow, postings map[string][]*PostingRow, openings map[string]string, foreign func(*string) string) error {
	for _, t := range txs {
		if t.DeletedAt != nil {
			continue
		}
		var legs []*PostingRow
		for _, p := range postings[t.ID] {
			if foreign(p.PaymentAccountID) != "" {
				legs = append(legs, p)
			}
		}
		if len(legs) == 1 && fixedLeg(Kind(t.Kind), origOf(legs[0])) {
			continue
		}
		for _, p := range legs {
			if since := openings[*p.PaymentAccountID]; t.Date < since {
				return inputError(CodeBeforeOpeningDate, fmt.Sprintf("這個外幣帳戶的開帳日是 %s，交易日不能比它早", since))
			}
		}
	}
	return nil
}

// changed：重算後的分錄和讀到的不同（台幣金額、匯率或估算標記）。
func changed(before []StoredPosting, after []*PostingRow) bool {
	for i, p := range after {
		b := before[i]
		if p.Amount != b.Amount || p.IsEstimate != b.IsEstimate || !sameRate(p.FxRate, b.FxRate) {
			return true
		}
	}
	return false
}

func sameRate(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// add 把一筆連帶交易放進送出：交易列照讀到的內容（不在 targets，Worker 不改它的版本），分錄整組換成重算後的，
// 稽核紀錄記外幣分錄的台幣金額和估算標記的變化。同幣別的轉帳兩邊的台幣金額只差正負號，看第一筆外幣分錄。
func (f fxPass) add(c cascaded) {
	before, tx := c.before, c.tx
	f.commit.Rows.Transactions = append(f.commit.Rows.Transactions, before.TransactionRow)
	for _, p := range tx.postings {
		f.commit.Rows.Postings = append(f.commit.Rows.Postings, *p)
	}
	a := f.audit
	if f.fills[before.ID] {
		a.reason = reasonFill
	}
	old, now := before.Postings[tx.legs[0]], tx.postings[tx.legs[0]]
	if old.Amount != now.Amount {
		o, n := jsonOf(abs(old.Amount)), jsonOf(abs(now.Amount))
		f.commit.Rows.AuditLog = append(f.commit.Rows.AuditLog, a.row(before.ID, "homeAmount", &o, &n))
	}
	if old.IsEstimate != now.IsEstimate {
		o, n := jsonOf(old.IsEstimate), jsonOf(now.IsEstimate)
		f.commit.Rows.AuditLog = append(f.commit.Rows.AuditLog, a.row(before.ID, "isEstimate", &o, &n))
	}
}
