package cliproto

import "context"

type MetaResult struct {
	HomeCurrency        string              `json:"home_currency"`
	AmountScale         int64               `json:"amount_scale"`
	SwatchCount         int                 `json:"swatch_count"`
	Currencies          []CurrencyMeta      `json:"currencies"`
	Icons               []string            `json:"icons"`
	AccountKinds        []AccountKindMeta   `json:"account_kinds"`
	PaymentMethods      []LabeledCode       `json:"payment_methods"`
	TxKinds             []LabeledCode       `json:"tx_kinds"`
	NameLimits          NameLimits          `json:"name_limits"`
	SystemSubcategories []SystemSubcategory `json:"system_subcategories"`
}

type CurrencyMeta struct {
	Code string `json:"code"`
}

type LabeledCode struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type AccountKindMeta struct {
	LabeledCode
	PaymentMethods []string `json:"payment_methods"`
	Countable      bool     `json:"countable"`
}

type NameLimits struct {
	Account     int `json:"account"`
	Category    int `json:"category"`
	Subcategory int `json:"subcategory"`
	Merchant    int `json:"merchant"`
	Tag         int `json:"tag"`
}

type SystemSubcategory struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func Meta(ctx context.Context, runner Runner) (Result[MetaResult], error) {
	if runner == nil {
		runner = ExecRunner{}
	}
	return (&Client{runner: runner}).Meta(ctx)
}

func (c *Client) Meta(ctx context.Context) (Result[MetaResult], error) {
	return call[MetaResult](ctx, c, invocation{args: []string{"meta"}})
}
