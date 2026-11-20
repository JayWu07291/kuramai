package rules

import (
	"fmt"
	"strings"
)

// 組裝回傳的 4 種有型別的錯誤。其他錯誤是使用者的輸入錯誤（*InputError）或程式錯誤。
//
//	錯誤                 意思                                 呼叫方的動作
//	*MissingError        記憶體帳本沒有組裝需要的內容         照清單補讀，再組裝
//	*ConflictError       目標交易的版本和排入時看到的不同     這筆排隊中的交易進入「衝突」
//	*LedgerVersionError  放進來的讀取來自不同的帳本版本號     丟掉記憶體帳本，全部重讀
//	*DuplicateError      同一筆交易在一次送出中出現 2 次      程式錯誤，停下

// MissingKind 是缺少的項目的種類。
type MissingKind string

const (
	// MissingTransaction：修改、刪除或補算的目標交易不在記憶體帳本中。ID 是交易 id，用依 id 讀交易補讀。
	MissingTransaction MissingKind = "transaction"
	// MissingCurrency：目標交易送出前或送出後記在這個幣別的外幣帳戶上，記憶體帳本沒有這個幣別的完整交易。
	// ID 是幣別，用依幣別讀外幣交易補讀（WithCurrency）。
	MissingCurrency MissingKind = "currency"
	// MissingAccount：目標交易送出前或送出後碰到這個現金帳戶，記憶體帳本沒有這個帳戶的完整交易。
	// ID 是付款帳戶 id，用依付款帳戶讀交易補讀（WithAccount）。
	MissingAccount MissingKind = "account"
	// MissingMarketRate：組裝需要（幣別 ID, 交易日 Date）的市場匯率，呼叫方沒有帶，也沒有回報取不到（見 market_rate.go）。
	// 呼叫方取得後放進 Rates.Market，取不到時放進 Rates.Unavailable。Required 是「必要」：補算的，和已經有金額、
	// 現在需要市場匯率、輸入裡沒有的交易的（連帶交易，或沒改交易日和幣別、改完變成不足額的修改）；
	// 否則是「可省略」：新交易和改了交易日或幣別的交易的。
	MissingMarketRate MissingKind = "market_rate"
)

// MissingItem 是一個缺少的項目。Date 和 Required 只有市場匯率的項目有。
type MissingItem struct {
	Kind     MissingKind
	ID       string
	Date     string
	Required bool
}

// MissingError：記憶體帳本沒有組裝需要的內容。Items 是這一輪能確定的全部項目：
// 第 1 輪是目標交易；第 2 輪是幣別、帳戶，和新交易、改了交易日或幣別的交易、補算的市場匯率；
// 第 3 輪是連帶交易的市場匯率。呼叫方全部補讀後再組裝。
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

// ConflictError：目標交易 TxID 現在的版本（Current）和排入時看到的版本（Seen）不同：別台裝置改過或刪除了它。
type ConflictError struct {
	TxID    string
	Seen    int
	Current int
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("交易 %s 排入時是版本 %d，現在是版本 %d", e.TxID, e.Seen, e.Current)
}

// LedgerVersionError：放進記憶體帳本的讀取（Read）和記憶體帳本（Ledger）的帳本版本號不同：讀取之間有別的送出。
type LedgerVersionError struct {
	Ledger int
	Read   int
}

func (e *LedgerVersionError) Error() string {
	return fmt.Sprintf("記憶體帳本是帳本版本號 %d，讀取是 %d", e.Ledger, e.Read)
}

// DuplicateError：交易 TxID 在一次送出中出現 2 次（例如同一筆交易修改 2 次）。這是呼叫方的程式錯誤。
type DuplicateError struct {
	TxID string
}

func (e *DuplicateError) Error() string {
	return fmt.Sprintf("交易 %s 在這次送出中出現 2 次", e.TxID)
}
