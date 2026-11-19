// Package rules 是 Kuramai 的規則套件：把使用者的修改算成要送出的內容。
//
// 套件不做 I/O：不讀時鐘、不連網路、不讀檔案、不碰資料庫。
// 今天的日期、匯率和需要的歷史都由呼叫的一方傳入，所以結果只由輸入決定（ADR-0008）。
package rules

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// HomeCurrency 是台幣。
const HomeCurrency = "TWD"

// Change 是使用者的一個修改。
type Change interface {
	change()
}

// NewTransaction 是新增一筆交易。Entry 是交易的內容。
type NewTransaction struct {
	TxID  string
	Entry Entry
}

// EditTransaction 是把一筆交易改成 Entry 的內容。
// Before 是讀取時的交易：它的版本放進 targets，它的內容是稽核紀錄的舊值。
type EditTransaction struct {
	Before StoredTransaction
	Entry  Entry
}

// DeleteTransaction 是刪除一筆交易（軟刪除）。Before 是讀取時的交易。
type DeleteTransaction struct {
	Before StoredTransaction
}

func (NewTransaction) change()    {}
func (EditTransaction) change()   {}
func (DeleteTransaction) change() {}

// History 是呼叫方讀到的相關歷史。每次讀取都帶帳本版本號，全部的讀取要是同一個帳本版本號：
// 版本號不同表示讀取之間有別的送出，呼叫方要重讀。這個比對由呼叫方（同步套件）負責。
type History struct {
	// MonthTransactions 是月份（YYYY-MM）→ 依月份讀交易列表（api-examples/transactions-200.json）讀到的交易，每筆帶分錄。
	// 過渡做法（#205）：只給取回已存匯率的 withStoredRates 用，可以缺少任何月份。「市場匯率是交易的輸入」的 ticket 刪除它。
	MonthTransactions map[string][]StoredTransaction
	// PaymentAccounts 是全部的付款帳戶，Subcategories 是全部的子類別。
	// 交易用到的付款帳戶或子類別不在其中時，AssembleCommit 回傳錯誤。
	PaymentAccounts []PaymentAccount
	Subcategories   []Subcategory
	// Categories 是全部的主類別（包含封存的）。
	Categories []Category
	// Tags 是全部的標籤。
	Tags []Tag
	// Merchants 是全部的店家。
	Merchants []Merchant
	// FxTransactions 是幣別 → 記在這個幣別外幣帳戶上、沒有刪除的全部交易，每筆帶全部分錄：
	// 依幣別讀外幣交易（api-examples/fx-transactions-200.json）讀到的。換匯成本從這個幣別的第一筆開始重算（ADR-0007）。
	// 目標交易送出前或送出後記在外幣帳戶上時，缺少那個幣別，AssembleCommit 回傳錯誤。
	FxTransactions map[string][]StoredTransaction
	// AccountTransactions 是付款帳戶 id → 記在這個帳戶上、沒有刪除的全部交易，每筆帶全部分錄：
	// 依付款帳戶讀交易（api-examples/account-transactions-200.json）讀到的。現金盤點用它算帳上餘額（BookBalance）；
	// 缺少盤點的帳戶時，AssembleCommit 回傳錯誤。
	AccountTransactions map[string][]StoredTransaction
}

// Rates 是呼叫方取得的匯率。
type Rates struct {
	// Market 是幣別 → 交易日（YYYY-MM-DD）→ 市場匯率（1 單位外幣的台幣）。台幣銀行帳戶付或收外幣時，
	// 和外幣帳戶沒有換匯成本或原幣餘額不夠時，用交易日的市場匯率估算；沒有那一天的匯率時，台幣金額先記 0，匯率是 null，由估算金額的補算（FillEstimate）補上。
	// 讀到的交易中已經估算過的那一天，不用再帶：AssembleCommit 沿用它的匯率。
	Market map[string]map[string]float64
}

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
	// 月彙總不在這裡：Worker 在寫入送出的同一個 batch 從分錄加總（ADR-0010）。
	// 帳戶、主類別、子類別、標籤、品項偏好：Worker 依 id（品項偏好依子類別和品項）upsert。
	PaymentAccounts []PaymentAccountRow `json:"payment_accounts"`
	Categories      []CategoryRow       `json:"categories"`
	Subcategories   []SubcategoryRow    `json:"subcategories"`
	Tags            []TagRow            `json:"tags"`
	ItemPreferences []ItemPreferenceRow `json:"item_preferences"`
	// Merchants 是新增、改名，或這次送出有交易記在上面的店家：Worker 依 id upsert。
	Merchants []MerchantRow `json:"merchants"`
}

// TransactionRow 是 transactions 表的一列：新增的目標交易是新的一列，修改和刪除的目標交易覆寫原本那列。
// 連帶交易（不在 targets，只有換匯成本重算改了它的分錄）的交易列照讀到的內容送出。
// 交易的版本不在這裡：版本由 Worker 依 targets 決定，連帶交易的版本不變。
type TransactionRow struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	Date          string         `json:"date"`
	Item          string         `json:"item"`
	MerchantID    *string        `json:"merchant_id"`
	Note          *string        `json:"note"`
	PaymentMethod *PaymentMethod `json:"payment_method"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
	DeletedAt     *string        `json:"deleted_at"`
	// ActualAmount 是現金盤點的實際金額（帳戶的幣別，外幣是百分之一單位），其他交易是 null。
	ActualAmount *int64 `json:"actual_amount"`
	// Input 是交易的輸入：JSON 物件，放交易種類和完整的 Entry（品項和付款方式是補過預設值的值，ADR-0013）。
	// 上面的 kind 到 actual_amount 是從輸入算出的結果，只給 Worker 篩選和列表用。修改表單和稽核快照用 Decode 讀輸入。
	// 這個欄位加入前存的交易讀到的是 null。
	Input json.RawMessage `json:"input"`
	// PendingFill 是「待補算」：交易需要市場匯率，輸入裡沒有（GLOSSARY「補算」）。由規則套件寫入，Worker 照它篩選。
	PendingFill bool `json:"pending_fill"`
}

// PostingRow 是 postings 表的一列。同一筆交易的分錄由 Worker 依 tx_id 整組取代。
// PaymentAccountID 和 SubcategoryID 剛好一個有值：分錄記在付款帳戶或子類別上。
// Amount 是整數台幣元。外幣欄位（OrigCurrency、OrigAmount、FxRate）在台幣分錄是 null。
// OrigAmount 是百分之一單位的原幣金額，FxRate 是交易當時 1 單位外幣的台幣：換匯成本、市場匯率，或電子支付的台幣 ÷ 原幣。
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
	commit := Commit{Targets: []Target{}, Rows: Rows{
		Transactions: []TransactionRow{}, Postings: []PostingRow{}, AuditLog: []AuditRow{},
		PaymentAccounts: []PaymentAccountRow{}, Categories: []CategoryRow{}, Subcategories: []SubcategoryRow{},
		Tags: []TagRow{}, ItemPreferences: []ItemPreferenceRow{}, Merchants: []MerchantRow{},
	}}
	stamp := in.Now.UTC().Format(time.RFC3339)
	// rates 是呼叫方帶的匯率，加上讀到的估算金額用過的匯率（見 withStoredRates）。
	rates := withStoredRates(in.Rates, in.History)
	// ledger 是目前為止的帳本：帳戶、分類、標籤的修改套用後更新它，後面的修改看得到（見 settings.go）。
	ledger := in.History
	settingsChanges := settings{commit: &commit, h: &ledger, at: stamp, seen: map[string]bool{}}
	// befores 是修改和刪除的目標交易讀取時的內容：換匯成本的重算從它們送出前的分錄開始找受影響的幣別。
	var befores []StoredTransaction
	// audits 寫目標交易的稽核紀錄，換匯成本重算後才執行：外幣交易的台幣金額（homeAmount）要等重算才知道。
	var audits []func()
	// fxFills 是要補算、記在外幣帳戶上的估算：換匯成本的重算補上它們，結果變了才放進送出（見 FillEstimate）。
	var fxFills []StoredTransaction
	// added 是目前為止新增的交易數。同一次送出的新交易，建立時間依修改的順序各晚 1 秒：
	// 換匯成本同一天依建立時間排序，一起送出的新交易（例如離線時先換匯再付款）才照記的順序算，之後讀回重算時也一樣。
	added := 0
	for _, c := range in.Changes {
		var err error
		var writeAudit func()
		switch c := c.(type) {
		case NewTransaction:
			var b built
			created := in.Now.UTC().Add(time.Duration(added) * time.Second).Format(time.RFC3339)
			added++
			if b, writeAudit, err = addTransaction(&commit, c, ledger, rates, audit{reasonNew, in.Actor, stamp}, created); err == nil {
				// 只有新增的交易更新店家的偏好：修改的可能是幾個月前的交易，例如補備註，不是「上次」。
				settingsChanges.useMerchant(b)
			}
		case EditTransaction:
			befores = append(befores, c.Before)
			writeAudit, err = editTransaction(&commit, c, ledger, rates, audit{reasonEdit, in.Actor, stamp})
		case DeleteTransaction:
			befores = append(befores, c.Before)
			writeAudit, err = deleteTransaction(&commit, c.Before, audit{reasonDelete, in.Actor, stamp})
		case FillEstimate:
			if err = checkNotDeleted(c.Before); err != nil {
				break
			}
			switch fillEstimate(&commit, c.Before, ledger, rates, audit{reasonFill, in.Actor, stamp}) {
			case filledOnHomeAccount:
				befores = append(befores, c.Before)
			case leftToFxPass:
				fxFills = append(fxFills, c.Before)
			}
		default:
			err = settingsChanges.apply(c)
		}
		if err != nil {
			return Commit{}, err
		}
		if writeAudit != nil {
			audits = append(audits, writeAudit)
		}
	}
	commit.Rows.Merchants = settingsChanges.merchantRows()
	// 同一筆交易只能是 1 個修改的目標或補算的交易：Worker 擋下重複的交易列。
	seen := map[string]bool{}
	for _, t := range commit.Rows.Transactions {
		if seen[t.ID] {
			return Commit{}, fmt.Errorf("交易 %s 在這次送出中出現 2 次", t.ID)
		}
		seen[t.ID] = true
	}
	fx := fxPass{commit: &commit, history: ledger, rates: rates, audit: audit{reasonFxCost, in.Actor, stamp}, fills: map[string]bool{}}
	for _, f := range fxFills {
		fx.fills[f.ID] = true
	}
	cascades, err := fx.run(append(slices.Clone(befores), fxFills...))
	if err != nil {
		return Commit{}, err
	}
	for _, writeAudit := range audits {
		writeAudit()
	}
	for _, c := range cascades {
		fx.add(c)
	}
	markPendingFill(&commit)
	return commit, nil
}

// addTransaction 放進新增的目標交易，回傳的函式寫它的稽核紀錄（見 AssembleCommit 的 audits）。
// created 是它的建立時間，也是修改時間。
func addTransaction(commit *Commit, c NewTransaction, h History, rates Rates, a audit, created string) (built, func(), error) {
	if o, ok := c.Entry.(OpeningBalance); ok && c.TxID != OpeningTxID(o.PaymentAccountID) {
		return built{}, nil, fmt.Errorf("期初餘額的 TxID 要是 OpeningTxID(%q)，收到 %s", o.PaymentAccountID, c.TxID)
	}
	b, err := build(c.Entry, usable{History: h, rates: rates, sent: commit})
	if err != nil {
		return built{}, nil, err
	}
	// 差額為 0 的現金盤點不記。
	if b.empty {
		return b, nil, nil
	}
	commit.Targets = append(commit.Targets, Target{TxID: c.TxID, Version: nil})
	commit.Rows.Transactions = append(commit.Rows.Transactions, b.row(c.TxID, created, created))
	commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(c.TxID)...)
	return b, func() {
		commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(c.TxID, nil, b.finalSnapshot(*commit, c.TxID), a)...)
	}, nil
}

func editTransaction(commit *Commit, c EditTransaction, h History, rates Rates, a audit) (func(), error) {
	before := c.Before
	if err := checkNotDeleted(before); err != nil {
		return nil, err
	}
	// 先擋下種類互改，再檢查其他欄位，和舊 TS 的 resolveFields 相同。
	if err := checkKindKept(Kind(before.Kind), c.Entry); err != nil {
		return nil, err
	}
	// 原本的內容只從輸入解碼，不從分錄反推。
	oldEntry, err := Decode(before)
	if err != nil {
		return nil, err
	}
	if err := checkAccountKept(before.ID, oldEntry, c.Entry); err != nil {
		return nil, err
	}
	b, err := build(c.Entry, usable{History: h, kept: keptOf(oldEntry), rates: rates, sent: commit, editing: before.ID})
	if err != nil {
		return nil, err
	}
	// 重算出的差額是 0 時，這筆盤點沒有意義，直接刪除（GLOSSARY「現金盤點」）。
	if b.empty {
		return deleteTransaction(commit, before, audit{reasonDelete, a.actor, a.at})
	}
	old, err := before.snapshot(oldEntry, h.PaymentAccounts)
	if err != nil {
		return nil, err
	}
	commit.Targets = append(commit.Targets, targetOf(before))
	commit.Rows.Transactions = append(commit.Rows.Transactions, b.row(before.ID, before.CreatedAt, a.at))
	// 分錄依交易整組取代：送出新的一組，Worker 刪掉舊的。
	commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(before.ID)...)
	return func() {
		commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(before.ID, old, b.finalSnapshot(*commit, before.ID), a)...)
	}, nil
}

// deleteTransaction 軟刪除一筆交易：交易列照舊，只填 deleted_at。分錄不送，留在 D1，讀取時依 deleted_at 排除。
func deleteTransaction(commit *Commit, before StoredTransaction, a audit) (func(), error) {
	if err := checkNotDeleted(before); err != nil {
		return nil, err
	}
	if Kind(before.Kind) == KindOpeningBalance {
		return nil, inputError(CodeNotDeletable, "期初餘額不能刪除，要歸零時把金額改成 0")
	}
	commit.Targets = append(commit.Targets, targetOf(before))
	row := before.TransactionRow
	row.UpdatedAt, row.DeletedAt = a.at, &a.at
	commit.Rows.Transactions = append(commit.Rows.Transactions, row)
	// 刪除只記一列：deletedAt 從沒有值變成刪除的時間。
	deletedAt := jsonOf(a.at)
	return func() {
		commit.Rows.AuditLog = append(commit.Rows.AuditLog, a.row(before.ID, "deletedAt", nil, &deletedAt))
	}, nil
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

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// keptOf 是交易原本（old 是它解碼出的內容）選的付款帳戶和子類別。
func keptOf(old Entry) map[string]bool {
	var ids []string
	switch e := old.(type) {
	case Expense:
		ids = []string{e.PaymentAccountID, e.SubcategoryID}
	case Income:
		ids = []string{e.PaymentAccountID, e.SubcategoryID}
	case Transfer:
		ids = []string{e.FromAccountID, e.ToAccountID}
	case CashCount:
		ids = []string{e.PaymentAccountID}
	case OpeningBalance:
		ids = []string{e.PaymentAccountID}
	}
	kept := map[string]bool{}
	for _, id := range ids {
		kept[id] = true
	}
	return kept
}

// checkKindKept 擋下種類互改：支出和收入可以互改，轉帳、現金盤點、期初餘額只能改成同一種。
func checkKindKept(before Kind, e Entry) error {
	var after Kind
	switch e.(type) {
	case Transfer:
		after = KindTransfer
	case CashCount:
		after = KindCashCount
	case OpeningBalance:
		after = KindOpeningBalance
	default:
		after = KindExpense
	}
	if before == KindIncome {
		before = KindExpense
	}
	if before == after {
		return nil
	}
	if before == KindTransfer || after == KindTransfer {
		if before == KindExpense || after == KindExpense {
			return inputError(CodeKindChanged, "轉帳不能改成支出或收入，支出和收入也不能改成轉帳")
		}
	}
	return inputError(CodeKindChanged, "現金盤點和期初餘額不能改成別種交易，別種交易也不能改成它們")
}

// checkAccountKept 擋下把現金盤點或期初餘額換到別的付款帳戶：盤點的是那個帳戶的錢包，期初餘額一個帳戶一筆。
// 種類已經由 checkKindKept 檢查過。txID 是交易的 id，old 是它原本的內容。
func checkAccountKept(txID string, old, e Entry) error {
	switch e := e.(type) {
	case CashCount:
		if before, ok := old.(CashCount); ok && before.PaymentAccountID != e.PaymentAccountID {
			return inputError(CodeInvalidPaymentAccount, "現金盤點不能換到別的現金帳戶")
		}
	case OpeningBalance:
		if txID != OpeningTxID(e.PaymentAccountID) {
			return inputError(CodeInvalidPaymentAccount, "期初餘額不能換到別的付款帳戶")
		}
	}
	return nil
}
