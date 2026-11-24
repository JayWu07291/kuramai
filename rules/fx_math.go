package rules

import (
	"math"
	"math/bits"
)

func mulDivSigned(orig, num, den int64) int64 {
	n := int64(mulDivRound(uint64(abs(orig)), uint64(num), uint64(den)))
	if orig < 0 {
		return -n
	}
	return n
}

func mulDivRound(a, b, c uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi >= c {
		return math.MaxInt64
	}
	q, r := bits.Div64(hi, lo, c)
	if r >= c-r {
		q++
	}
	return min(q, math.MaxInt64)
}

func rateOf(home, orig int64) *Rate {
	if orig == 0 {
		return nil
	}
	rate := Rate(float64(abs(home)) / float64(abs(orig)))
	return &rate
}

type Rate float64

func MulRate(orig int64, rate Rate) int64 {
	return int64(math.Round(float64(orig) * float64(rate)))
}
