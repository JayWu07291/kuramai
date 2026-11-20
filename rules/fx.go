package rules

// 換匯成本（GLOSSARY「換匯成本」、ADR-0007、ADR-0011）：同一個幣別的所有外幣帳戶合起來是一個池（原幣餘額和台幣成本），
// 依交易日的順序，從這個幣別的第一筆外幣交易開始重算；同一天的順序見 replay.go 的 walk。
// 重算是重放（replay.go）的一部分：重放維護每個幣別的池和還沒補足的流出，編碼（build）讀池算出台幣金額。
//
//   - 流入來源：期初餘額、台幣換外幣的兌換（台幣金額固定），外幣收入、外幣現金盤點多出來的差額（交易日的市場匯率）。
//     流入來源先補足最早的未補足，被補足的部分改用這筆流入的匯率，剩下的才加進池。
//   - 流出：付款、換回台幣、現金盤點的短少。池夠付的部分用換匯成本。不夠的部分是未補足，用交易日的市場匯率估算，不加進池。
//   - 同幣別帳戶之間的轉帳不進出池：有換匯成本時用換匯成本，沒有時用市場匯率估算，等下一筆流入來源改寫。
//     轉出帳戶早於開帳日的轉帳例外：它的原幣從池外面進來，依換匯成本進池，或改寫後才進池。
//
// 外幣金額（orig_amount、外幣交易的 Amount）一律是百分之一單位：50,000 日圓是 5,000,000，10.5 美元是 1,050。
// 金額全部用整數算，見 fx_math.go。

// FxGainLossID 是系統子類別「匯兌損益」的 id（ADR-0006），由 api/migrations 的預設子類別建立。
const FxGainLossID = "fx-gain-loss"

// reasonFxCost 是連帶交易的稽核紀錄的原因：使用者沒有改它，換匯成本重算後它的台幣金額或估算標記變了。
const reasonFxCost = "換匯成本重算"

// fxValue 是一筆外幣分錄算出的台幣金額（外幣帳戶那一邊，流入為正）、分錄的 fx_rate 和估算標記。
// rate 是 nil 表示沒有市場匯率：需要市場匯率的部分先記 0，由估算金額的補算（FillEstimate）補上。
type fxValue struct {
	amount   int64
	rate     *int64
	estimate bool
}

// fxState 是某筆交易之前這個幣別的池：原幣餘額（百分之一單位）和台幣成本。兩者都不是負數。
type fxState struct{ balance, cost int64 }

// pay 是池付原幣 orig（正數）：夠付的部分 covered，和它依換匯成本的台幣金額 paid = round(covered × 台幣成本 ÷ 原幣餘額)。
// 剛好用完時扣掉剩下的台幣成本，不留下進位的零頭。
func (s fxState) pay(orig int64) (covered, paid int64) {
	covered = min(orig, max(s.balance, 0))
	switch {
	case covered <= 0:
		return 0, 0
	case covered == s.balance:
		return covered, s.cost
	}
	return covered, int64(mulDivRound(uint64(covered), uint64(max(s.cost, 0)), uint64(s.balance)))
}

// setter 依外幣帳戶那一邊的台幣金額 v 改寫一筆交易的分錄。
type setter func(postings []PostingRow, v fxValue)

// pair 是 2 筆原幣分錄的 setter：第 leg 筆（外幣帳戶上的那筆）記 v，另一筆是它的相反數，加總為 0。兩筆都記匯率和估算標記。
func pair(leg int) setter {
	return func(postings []PostingRow, v fxValue) {
		for i := range postings {
			amount := v.amount
			if i != leg {
				amount = -amount
			}
			postings[i].Amount, postings[i].FxRate, postings[i].IsEstimate = amount, v.rate, v.estimate
		}
	}
}

// outflow 是一筆流出在池裡的情況。orig 是付出的原幣（正數）。covered 是池夠付的部分，paid 是它依換匯成本的台幣金額。
// short 是還沒補足的原幣（未補足），filled 是之後的流入來源補足的部分的台幣金額。
// 重放走完後依最後的 short 算出台幣金額（value），用 set 改寫分錄。
//
// waits 是沒有換匯成本時同幣別帳戶之間的轉帳：它不進出池，整筆等流入補足。之後的第 1 筆流入來源用自己的匯率改寫它，
// 不消耗那筆流入的原幣（見 walkState.flow）。
//
// enters 是轉出帳戶早於開帳日、只有轉入那邊算進池的等待中的轉帳：它的原幣從池外面進來，所以改寫後是流入來源，
// 在改寫它的那筆流入之前進池：先補足最早的未補足，剩下的加進池。
type outflow struct {
	currency                           string
	orig, covered, paid, filled, short int64
	set                                setter
	waits, enters                      bool
}

// value 是流出的台幣金額：paid + filled + 未補足依市場匯率 rate 的估算 round(short × 匯率 ÷ 10^10)。
// 還有一部分未補足時整筆是估算。rate 是 nil 時估算的部分先記 0。
func (o *outflow) value(rate *int64) fxValue {
	home := o.paid + o.filled
	if o.short > 0 && rate != nil {
		home += int64(mulDivRound(uint64(o.short), uint64(*rate), estimateDivisor))
	}
	return fxValue{amount: -home, rate: rateOf(home, o.orig), estimate: o.short > 0}
}

// inflow 是一筆流入來源：原幣 orig（正數）和它的台幣金額 home（不是負數）。
type inflow struct {
	currency   string
	orig, home int64
}

// revaluedAudit 是重算後結果變了的交易（連帶交易、補算的交易）的稽核紀錄：外幣分錄的台幣金額和估算標記的變化。
// 看第一筆有原幣金額的分錄：同一筆交易的外幣分錄台幣金額只差正負號，估算標記相同。
func revaluedAudit(before, after StoredTransaction, a audit) []AuditRow {
	old, okOld := firstForeign(before.Postings)
	now, okNow := firstForeign(after.Postings)
	if !okOld || !okNow {
		return nil
	}
	var rows []AuditRow
	if abs(old.Amount) != abs(now.Amount) {
		o, n := jsonOf(abs(old.Amount)), jsonOf(abs(now.Amount))
		rows = append(rows, a.row(before.ID, "homeAmount", &o, &n))
	}
	if old.IsEstimate != now.IsEstimate {
		o, n := jsonOf(old.IsEstimate), jsonOf(now.IsEstimate)
		rows = append(rows, a.row(before.ID, "isEstimate", &o, &n))
	}
	return rows
}

func firstForeign(postings []StoredPosting) (StoredPosting, bool) {
	for _, p := range postings {
		if p.OrigCurrency != nil {
			return p, true
		}
	}
	return StoredPosting{}, false
}
