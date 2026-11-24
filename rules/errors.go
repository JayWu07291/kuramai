package rules

import (
	"fmt"
	"strings"
)

type MissingKind string

const (
	MissingTransaction MissingKind = "transaction"
	MissingCurrency    MissingKind = "currency"
	MissingAccount     MissingKind = "account"
	MissingMarketRate  MissingKind = "market_rate"
)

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
		parts[i] = string(it.Kind) + " " + it.ID
		if it.Kind == MissingMarketRate {
			need := "可省略"
			if it.Required {
				need = "必要"
			}
			parts[i] += " " + it.Date + "（" + need + "）"
		}
	}
	return "記憶體帳本缺少：" + strings.Join(parts, "、")
}

type ConflictError struct {
	TxID    string
	Seen    int
	Current int
	Theirs  StoredTransaction
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("交易 %s 排入時是版本 %d，現在是版本 %d", e.TxID, e.Seen, e.Current)
}

type LedgerVersionError struct {
	Ledger int
	Read   int
}

func (e *LedgerVersionError) Error() string {
	return fmt.Sprintf("記憶體帳本是帳本版本號 %d，讀取是 %d", e.Ledger, e.Read)
}

type DuplicateError struct {
	TxID string
}

func (e *DuplicateError) Error() string {
	return fmt.Sprintf("交易 %s 在這次送出中出現 2 次", e.TxID)
}
