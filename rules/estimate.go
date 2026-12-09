package rules

type FillEstimate struct {
	TxID string
}

func (FillEstimate) change() {}
