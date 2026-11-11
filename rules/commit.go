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

// Expense 是一筆支出的內容。目前只支援台幣。
type Expense struct {
	Date             string // 交易日，YYYY-MM-DD
	Item             string
	Note             string // 選填，空字串表示沒填
	SubcategoryID    string
	PaymentAccountID string
	PaymentMethod    PaymentMethod
	Amount           int64 // 原幣金額，正數
	Currency         string
}

// NewExpense 是新增一筆支出。
type NewExpense struct {
	TxID string
	Expense
}

// EditExpense 是把一筆交易改成 Expense 的內容。
// Before 是讀取時的交易：它的版本放進 targets，它的內容是稽核紀錄的舊值。
type EditExpense struct {
	Before StoredTransaction
	Expense
}

// DeleteTransaction 是刪除一筆交易（軟刪除）。Before 是讀取時的交易。
type DeleteTransaction struct {
	Before StoredTransaction
}

func (NewExpense) change()        {}
func (EditExpense) change()       {}
func (DeleteTransaction) change() {}

// History 是呼叫方讀到的相關歷史。每次讀取都帶帳本版本號，全部的讀取要是同一個帳本版本號：
// 版本號不同表示讀取之間有別的送出，呼叫方要重讀。這個比對由呼叫方（同步套件）負責。
type History struct {
	// MonthTransactions 是受影響的每個月份（YYYY-MM）的全部交易，每筆帶分錄：依月份讀交易列表（api-examples/transactions-200.json）讀到的。
	// 受影響的月份是目標交易送出前和送出後的交易日所在的月份。缺少任何一個時，AssembleCommit 回傳錯誤。
	MonthTransactions map[string][]StoredTransaction
}

// Rates 是呼叫方取得的匯率。台幣支出用不到；之後的規則需要時再加欄位。
type Rates struct{}

// CommitInput 是送出的組裝的輸入。
type CommitInput struct {
	Changes []Change
	History History
	// Now 是今天的日期和時間，用來寫建立、修改、刪除和稽核紀錄的時間。
	Now   time.Time
	Rates Rates
	// Actor 是操作的裝置，例如 "iphone"、"windows"，寫進稽核紀錄。
	Actor string
}

// Commit 是送出的內容中由規則套件決定的部分：targets 和 rows。
// commitId 和 ledgerVersion 由同步套件填入。
type Commit struct {
	Targets []Target `json:"targets"`
	Rows    Rows     `json:"rows"`
}

// Target 是一筆目標交易。Version 是讀取時的版本，nil 表示新增。
type Target struct {
	TxID    string `json:"txId"`
	Version *int   `json:"version"`
}

// Rows 是依資料表分開的列，Worker 照表套用，不分辨操作種類。
type Rows struct {
	Transactions []TransactionRow `json:"transactions"`
	Postings     []PostingRow     `json:"postings"`
	AuditLog     []AuditRow       `json:"audit_log"`
	// MonthlySummary 是受影響每一格的新值，見 MonthlySummaryRow。
	MonthlySummary []MonthlySummaryRow `json:"monthly_summary"`
}

// TransactionRow 是 transactions 表的一列：新增的目標交易是新的一列，修改和刪除的目標交易覆寫原本那列。
// 交易的版本不在這裡：版本由 Worker 依 targets 決定。
type TransactionRow struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	Date          string         `json:"date"`
	Item          string         `json:"item"`
	Note          *string        `json:"note"`
	PaymentMethod *PaymentMethod `json:"payment_method"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
	DeletedAt     *string        `json:"deleted_at"`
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
	commit := Commit{Targets: []Target{}, Rows: Rows{Transactions: []TransactionRow{}, Postings: []PostingRow{}, AuditLog: []AuditRow{}}}
	stamp := in.Now.UTC().Format(time.RFC3339)
	// befores 是修改和刪除的目標交易讀取時的內容：它們的分錄所在的格也受影響。
	var befores []StoredTransaction
	for _, c := range in.Changes {
		var err error
		switch c := c.(type) {
		case NewExpense:
			err = addExpense(&commit, c, audit{reasonNew, in.Actor, stamp})
		case EditExpense:
			befores = append(befores, c.Before)
			err = editExpense(&commit, c, audit{reasonEdit, in.Actor, stamp})
		case DeleteTransaction:
			befores = append(befores, c.Before)
			err = deleteTransaction(&commit, c.Before, audit{reasonDelete, in.Actor, stamp})
		default:
			err = fmt.Errorf("不支援的修改：%T", c)
		}
		if err != nil {
			return Commit{}, err
		}
	}
	// 同一筆交易只能是 1 個修改的目標：否則它的分錄會重複計入月彙總，Worker 也會擋下重複的目標交易。
	seen := map[string]bool{}
	for _, t := range commit.Targets {
		if seen[t.TxID] {
			return Commit{}, fmt.Errorf("交易 %s 在這次送出中出現 2 次", t.TxID)
		}
		seen[t.TxID] = true
	}
	summary, err := monthlySummary(commit, befores, in.History)
	if err != nil {
		return Commit{}, err
	}
	commit.Rows.MonthlySummary = summary
	return commit, nil
}

func addExpense(commit *Commit, e NewExpense, a audit) error {
	if err := checkExpense(e.Expense); err != nil {
		return err
	}
	commit.Targets = append(commit.Targets, Target{TxID: e.TxID, Version: nil})
	commit.Rows.Transactions = append(commit.Rows.Transactions, expenseRow(e.TxID, e.Expense, a.at, a.at))
	commit.Rows.Postings = append(commit.Rows.Postings, expensePostings(e.TxID, e.Expense)...)
	commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(e.TxID, nil, expenseSnapshot(e.Expense), a)...)
	return nil
}

func editExpense(commit *Commit, e EditExpense, a audit) error {
	before := e.Before
	if err := checkNotDeleted(before); err != nil {
		return err
	}
	if err := checkExpense(e.Expense); err != nil {
		return err
	}
	old, err := before.snapshot()
	if err != nil {
		return err
	}
	commit.Targets = append(commit.Targets, targetOf(before))
	commit.Rows.Transactions = append(commit.Rows.Transactions, expenseRow(before.ID, e.Expense, before.CreatedAt, a.at))
	// 分錄依交易整組取代：送出新的一組，Worker 刪掉舊的。
	commit.Rows.Postings = append(commit.Rows.Postings, expensePostings(before.ID, e.Expense)...)
	commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(before.ID, old, expenseSnapshot(e.Expense), a)...)
	return nil
}

// deleteTransaction 軟刪除一筆交易：交易列照舊，只填 deleted_at。分錄不送，留在 D1，讀取時依 deleted_at 排除。
func deleteTransaction(commit *Commit, before StoredTransaction, a audit) error {
	if err := checkNotDeleted(before); err != nil {
		return err
	}
	commit.Targets = append(commit.Targets, targetOf(before))
	commit.Rows.Transactions = append(commit.Rows.Transactions, TransactionRow{
		ID:            before.ID,
		Kind:          before.Kind,
		Date:          before.Date,
		Item:          before.Item,
		Note:          before.Note,
		PaymentMethod: before.PaymentMethod,
		CreatedAt:     before.CreatedAt,
		UpdatedAt:     a.at,
		DeletedAt:     &a.at,
	})
	// 刪除只記一列：deletedAt 從沒有值變成刪除的時間。
	deletedAt := jsonOf(a.at)
	commit.Rows.AuditLog = append(commit.Rows.AuditLog, a.row(before.ID, "deletedAt", nil, &deletedAt))
	return nil
}

// checkNotDeleted 擋下已刪除的交易：已刪除的交易不能再修改或刪除。
func checkNotDeleted(t StoredTransaction) error {
	if t.DeletedAt != nil {
		return fmt.Errorf("交易 %s 已經刪除，不能再修改或刪除", t.ID)
	}
	return nil
}

// targetOf 是修改或刪除的目標交易：版本是讀取時的版本。
func targetOf(t StoredTransaction) Target {
	version := t.Version
	return Target{TxID: t.ID, Version: &version}
}

func checkExpense(e Expense) error {
	// 外幣支出要換匯成本或估算金額才算得出台幣，那些規則還沒移植。
	if e.Currency != HomeCurrency {
		return fmt.Errorf("目前只支援台幣支出，收到 %s", e.Currency)
	}
	return nil
}

func expenseRow(txID string, e Expense, createdAt, updatedAt string) TransactionRow {
	method := e.PaymentMethod
	return TransactionRow{
		ID:            txID,
		Kind:          "expense",
		Date:          e.Date,
		Item:          e.Item,
		Note:          optional(e.Note),
		PaymentMethod: &method,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}
}

// expensePostings：子類別 +金額、付款帳戶 −金額，加總為 0。
func expensePostings(txID string, e Expense) []PostingRow {
	return []PostingRow{
		{TxID: txID, SubcategoryID: &e.SubcategoryID, Amount: e.Amount},
		{TxID: txID, PaymentAccountID: &e.PaymentAccountID, Amount: -e.Amount},
	}
}

func expenseSnapshot(e Expense) snapshot {
	return snapshot{
		"kind":             "expense",
		"date":             e.Date,
		"item":             e.Item,
		"note":             optional(e.Note),
		"subcategoryId":    e.SubcategoryID,
		"paymentAccountId": e.PaymentAccountID,
		"paymentMethod":    e.PaymentMethod,
		"amount":           e.Amount,
		"currency":         e.Currency,
	}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
