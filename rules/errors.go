package rules

import "strings"

type MissingKind string

const MissingMarketRate MissingKind = "market_rate"

type MissingItem struct {
	Kind     MissingKind
	ID       string
	Date     string
	Required bool
}

type MissingError struct {
	Items []MissingItem
}

func (e *MissingError) Error() string {
	parts := make([]string, len(e.Items))
	for i, it := range e.Items {
		need := "可省略"
		if it.Required {
			need = "必要"
		}
		parts[i] = string(it.Kind) + " " + it.ID + " " + it.Date + "（" + need + "）"
	}
	return "寫入缺少：" + strings.Join(parts, "、")
}
