package rules

import (
	"math"
	"strconv"
)

// 換匯成本（GLOSSARY「換匯成本」、ADR-0007）：同一個幣別的所有外幣帳戶合起來算一個移動加權平均，
// 依交易日的順序，從這個幣別的第一筆外幣交易開始重算；同一天的順序見 replay.go 的 walk。移植自 worker/src/fx-cost.ts。
// 重算是重放（replay.go）的一部分：重放維護每個幣別的池，編碼（build）讀它算出依換匯成本的台幣金額。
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

// fxState 是某筆交易之前這個幣別的池：原幣餘額（百分之一單位）和台幣成本。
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
