package rules

import (
	"math"
	"math/bits"
)

// 整數運算（#211）：金額全部用整數算，iPhone（arm64）和 Windows（amd64）對同一份資料必定算出相同的台幣金額。
// 規則套件的金額計算不用 float64。

// RateScale 是匯率的單位：市場匯率和分錄的 fx_rate 是 1 單位外幣的台幣 × 10^8。
const RateScale = 100_000_000

// estimateDivisor：原幣是百分之一單位、匯率是 × 10^8，估算金額 = |原幣| × 匯率 ÷ 10^10。
const estimateDivisor = 100 * RateScale

// mulDivSigned 是 round(|orig| × num ÷ den)，帶上 orig 的正負號。.5 往遠離 0 的方向進位：
// 依絕對值進位再補回正負號，分錄的正負兩邊才會一樣大。num 和 den 是正的。
func mulDivSigned(orig, num, den int64) int64 {
	n := int64(mulDivRound(uint64(abs(orig)), uint64(num), uint64(den)))
	if orig < 0 {
		return -n
	}
	return n
}

// mulDivRound 是 round(a × b ÷ c)，.5 進位。a × b 用 128 位元，超過 int64 也正確。
// 商超過 int64 的金額不存在；那時回傳 math.MaxInt64，不 panic。
func mulDivRound(a, b, c uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi >= c {
		return math.MaxInt64
	}
	q, r := bits.Div64(hi, lo, c)
	// r ≥ c − r 就是 2r ≥ c，不會溢位。
	if r >= c-r {
		q++
	}
	return min(q, math.MaxInt64)
}

// rateOf 是分錄的 fx_rate：台幣金額 home ÷ 原幣 orig（百分之一單位）× 10^8，四捨五入。只給畫面顯示，不參與計算和比對。
// 原幣是 0 時沒有匯率。
func rateOf(home, orig int64) *int64 {
	if orig == 0 {
		return nil
	}
	rate := int64(mulDivRound(uint64(abs(home)), estimateDivisor, uint64(abs(orig))))
	return &rate
}
