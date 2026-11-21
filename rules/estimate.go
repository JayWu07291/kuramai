package rules

const reasonFill = "估算金額補算"

type FillEstimate struct {
	TxID string
}

func (FillEstimate) change() {}
