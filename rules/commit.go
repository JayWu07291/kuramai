// Package rules 是 Kuramai 的規則套件：把使用者的修改算成要送出的內容。
//
// 套件不做 I/O：不讀時鐘、不連網路、不讀檔案、不碰資料庫。
// 今天的日期、匯率和需要的歷史都由呼叫的一方傳入，所以結果只由輸入決定（ADR-0008）。
package rules

import (
	"fmt"
	"time"
)

// HomeCurrency 是台幣。
const HomeCurrency = "TWD"

// PaymentMethod 是付款方式（GLOSSARY「付款方式」）。
type PaymentMethod string

const (
	Cash     PaymentMethod = "cash"
	Card     PaymentMethod = "card"
	Transfer PaymentMethod = "transfer"
	EPay     PaymentMethod = "epay"
)

// Change 是使用者的一個修改。
type Change interface {
	change()
}

// NewExpense 是新增一筆支出。目前只支援台幣。
type NewExpense struct {
	TxID             string
	Date             string // 交易日，YYYY-MM-DD
	Item             string
	Note             string // 選填，空字串表示沒填
	SubcategoryID    string
	PaymentAccountID string
	PaymentMethod    PaymentMethod
	Amount           int64 // 原幣金額，正數
	Currency         string
}

func (NewExpense) change() {}

// History 是呼叫方讀到的相關歷史，例如某個幣別的全部外幣分錄。
// 台幣支出用不到歷史；之後的規則需要時再加欄位。
type History struct{}

// Rates 是呼叫方取得的匯率。台幣支出用不到；之後的規則需要時再加欄位。
type Rates struct{}

// CommitInput 是送出的組裝的輸入。
type CommitInput struct {
	Changes []Change
	History History
	// Now 是今天的日期和時間，用來寫建立和修改時間。
	Now   time.Time
	Rates Rates
}

// Commit 是送出的內容中由規則套件決定的部分：targets 和 rows。
// commitId 和 ledgerVersion 由同步套件填入。
type Commit struct {
	Targets []Target `json:"targets"`
	Rows    Rows     `json:"rows"`
}

// Target 是一筆目標交易。Version 是 nil 表示新增。
type Target struct {
	TxID    string `json:"txId"`
	Version *int   `json:"version"`
}

// Rows 是依資料表分開的列，Worker 照表套用，不分辨操作種類。
type Rows struct {
	Transactions []TransactionRow `json:"transactions"`
	Postings     []PostingRow     `json:"postings"`
}

// TransactionRow 是 transactions 表的一列（upsert）。
// 交易的版本不在這裡：版本由 Worker 依 targets 決定。
type TransactionRow struct {
	ID            string        `json:"id"`
	Kind          string        `json:"kind"`
	Date          string        `json:"date"`
	Item          string        `json:"item"`
	Note          *string       `json:"note"`
	PaymentMethod PaymentMethod `json:"payment_method"`
	CreatedAt     string        `json:"created_at"`
	UpdatedAt     string        `json:"updated_at"`
	DeletedAt     *string       `json:"deleted_at"`
}

// PostingRow 是 postings 表的一列。同一筆交易的分錄由 Worker 依 tx_id 整組取代。
// PaymentAccountID 和 SubcategoryID 剛好一個有值：分錄記在付款帳戶或子類別上。
// Amount 是整數台幣元。外幣欄位（OrigCurrency、OrigAmount、FxRate）在台幣分錄是 null。
type PostingRow struct {
	TxID             string   `json:"tx_id"`
	PaymentAccountID *string  `json:"payment_account_id"`
	SubcategoryID    *string  `json:"subcategory_id"`
	Amount           int64    `json:"amount"`
	OrigCurrency     *string  `json:"orig_currency"`
	OrigAmount       *int64   `json:"orig_amount"`
	FxRate           *float64 `json:"fx_rate"`
	IsEstimate       bool     `json:"is_estimate"`
}

// AssembleCommit 把使用者的修改組成要送出的 targets 和 rows。
func AssembleCommit(in CommitInput) (Commit, error) {
	commit := Commit{Targets: []Target{}, Rows: Rows{Transactions: []TransactionRow{}, Postings: []PostingRow{}}}
	for _, c := range in.Changes {
		switch c := c.(type) {
		case NewExpense:
			if err := addExpense(&commit, c, in.Now); err != nil {
				return Commit{}, err
			}
		default:
			return Commit{}, fmt.Errorf("不支援的修改：%T", c)
		}
	}
	return commit, nil
}

func addExpense(commit *Commit, e NewExpense, now time.Time) error {
	// 外幣支出要換匯成本或估算金額才算得出台幣，那些規則還沒移植。
	if e.Currency != HomeCurrency {
		return fmt.Errorf("目前只支援台幣支出，收到 %s", e.Currency)
	}
	stamp := now.UTC().Format(time.RFC3339)
	commit.Targets = append(commit.Targets, Target{TxID: e.TxID, Version: nil})
	commit.Rows.Transactions = append(commit.Rows.Transactions, TransactionRow{
		ID:            e.TxID,
		Kind:          "expense",
		Date:          e.Date,
		Item:          e.Item,
		Note:          optional(e.Note),
		PaymentMethod: e.PaymentMethod,
		CreatedAt:     stamp,
		UpdatedAt:     stamp,
	})
	// 支出：子類別 +金額、付款帳戶 −金額，加總為 0。
	commit.Rows.Postings = append(commit.Rows.Postings,
		PostingRow{TxID: e.TxID, SubcategoryID: &e.SubcategoryID, Amount: e.Amount},
		PostingRow{TxID: e.TxID, PaymentAccountID: &e.PaymentAccountID, Amount: -e.Amount},
	)
	return nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
