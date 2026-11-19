// Package rules 是 Kuramai 的規則套件：把使用者的修改算成要送出的內容。
//
// 套件不做 I/O：不讀時鐘、不連網路、不讀檔案、不碰資料庫。
// 今天的日期、匯率和讀到的帳本（記憶體帳本，Ledger）都由呼叫的一方傳入，所以結果只由輸入決定（ADR-0008）。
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

// EditTransaction 是把交易 TxID 改成 Entry 的內容。SeenVersion 是排入時看到的版本：放進 targets。
// 舊內容（稽核紀錄的舊值）從記憶體帳本取。記憶體帳本中的版本和 SeenVersion 不同時，組裝回傳 *ConflictError。
type EditTransaction struct {
	TxID        string
	Entry       Entry
	SeenVersion int
}

// DeleteTransaction 是刪除交易 TxID（軟刪除）。SeenVersion 是排入時看到的版本。
type DeleteTransaction struct {
	TxID        string
	SeenVersion int
}

func (NewTransaction) change()    {}
func (EditTransaction) change()   {}
func (DeleteTransaction) change() {}

// Rates 是呼叫方取得的匯率。
type Rates struct {
	// Market 是幣別 → 交易日（YYYY-MM-DD）→ 市場匯率（1 單位外幣的台幣）。台幣銀行帳戶付或收外幣時，
	// 和外幣帳戶沒有換匯成本或原幣餘額不夠時，用交易日的市場匯率估算；沒有那一天的匯率時，台幣金額先記 0，匯率是 null，由估算金額的補算（FillEstimate）補上。
	// 記憶體帳本的交易中已經估算過的那一天，不用再帶：組裝沿用它的匯率。
	Market map[string]map[string]float64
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

// Assemble 把使用者的修改組成要送出的 targets 和 rows（組裝）。記憶體帳本不變：收到 200 後用 Apply 套用。
// 回傳的錯誤見 errors.go：缺少內容時是 *MissingError，第 1 輪列出不在記憶體帳本的目標交易，第 2 輪列出幣別和帳戶。
func (l Ledger) Assemble(in AssembleInput) (Commit, error) {
	if err := checkDuplicates(in.Changes); err != nil {
		return Commit{}, err
	}
	if err := l.checkTargets(in.Changes); err != nil {
		return Commit{}, err
	}
	commit := Commit{Targets: []Target{}, Rows: Rows{
		Transactions: []TransactionRow{}, Postings: []PostingRow{}, AuditLog: []AuditRow{},
		PaymentAccounts: []PaymentAccountRow{}, Categories: []CategoryRow{}, Subcategories: []SubcategoryRow{},
		Tags: []TagRow{}, ItemPreferences: []ItemPreferenceRow{}, Merchants: []MerchantRow{},
	}}
	stamp := in.Now.UTC().Format(time.RFC3339)
	// rates 是呼叫方帶的匯率，加上記憶體帳本中估算金額用過的匯率（見 withStoredRates）。
	rates := withStoredRates(in.Rates, l)
	// set 是目前為止的設定：帳戶、分類、標籤的修改套用後更新它，後面的修改看得到（見 settings.go）。
	set := l.settings
	need := &missing{}
	settingsChanges := settings{commit: &commit, set: &set, at: stamp, seen: map[string]bool{}}
	use := func() usable { return usable{Settings: set, ledger: l, need: need, rates: rates, sent: &commit} }
	// befores 是修改和刪除的目標交易送出前的內容：換匯成本的重算從它們送出前的分錄開始找受影響的幣別。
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
			if b, writeAudit, err = addTransaction(&commit, c, use(), audit{reasonNew, in.Actor, stamp}, created); err == nil {
				// 只有新增的交易更新店家的偏好：修改的可能是幾個月前的交易，例如補備註，不是「上次」。
				settingsChanges.useMerchant(b)
			}
		case EditTransaction:
			before := l.txs[c.TxID]
			befores = append(befores, before)
			writeAudit, err = editTransaction(&commit, before, c.Entry, use(), audit{reasonEdit, in.Actor, stamp})
		case DeleteTransaction:
			before := l.txs[c.TxID]
			befores = append(befores, before)
			writeAudit, err = deleteTransaction(&commit, before, audit{reasonDelete, in.Actor, stamp})
		case FillEstimate:
			before := l.txs[c.TxID]
			if err = checkNotDeleted(before); err != nil {
				break
			}
			switch fillEstimate(&commit, before, set.PaymentAccounts, rates, audit{reasonFill, in.Actor, stamp}) {
			case filledOnHomeAccount:
				befores = append(befores, before)
			case leftToFxPass:
				fxFills = append(fxFills, before)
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
	fx := fxPass{commit: &commit, need: need, settings: set, ledger: l, rates: rates, audit: audit{reasonFxCost, in.Actor, stamp}, fills: map[string]bool{}}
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

// targetID 是修改、刪除或補算的交易的 id，和它是不是要有排入時看到的版本。新增和設定的修改回傳空字串。
func targetID(c Change) (id string, versioned bool) {
	switch c := c.(type) {
	case NewTransaction:
		return c.TxID, false
	case EditTransaction:
		return c.TxID, true
	case DeleteTransaction:
		return c.TxID, true
	case FillEstimate:
		return c.TxID, false
	}
	return "", false
}

// checkDuplicates 擋下同一筆交易在一次送出中出現 2 次：Worker 擋下重複的交易列，這是呼叫方的程式錯誤。
func checkDuplicates(changes []Change) error {
	seen := map[string]bool{}
	for _, c := range changes {
		id, _ := targetID(c)
		if id == "" {
			continue
		}
		if seen[id] {
			return &DuplicateError{TxID: id}
		}
		seen[id] = true
	}
	return nil
}

// checkTargets 是第 1 輪：修改、刪除和補算的目標交易要在記憶體帳本中，缺少的一次全部列出。
// 都在時，修改和刪除的目標交易現在的版本要等於排入時看到的版本：別台改過或刪除時是衝突。
func (l Ledger) checkTargets(changes []Change) error {
	var lack []MissingItem
	for _, c := range changes {
		if _, isNew := c.(NewTransaction); isNew {
			continue
		}
		if id, _ := targetID(c); id != "" {
			if _, ok := l.txs[id]; !ok {
				lack = append(lack, MissingItem{Kind: MissingTransaction, ID: id})
			}
		}
	}
	if len(lack) > 0 {
		return &MissingError{Items: lack}
	}
	for _, c := range changes {
		var seen int
		switch c := c.(type) {
		case EditTransaction:
			seen = c.SeenVersion
		case DeleteTransaction:
			seen = c.SeenVersion
		default:
			continue
		}
		id, _ := targetID(c)
		if current := l.txs[id].Version; current != seen {
			return &ConflictError{TxID: id, Seen: seen, Current: current}
		}
	}
	return nil
}

// addTransaction 放進新增的目標交易，回傳的函式寫它的稽核紀錄（見 Assemble 的 audits）。
// created 是它的建立時間，也是修改時間。
func addTransaction(commit *Commit, c NewTransaction, u usable, a audit, created string) (built, func(), error) {
	if o, ok := c.Entry.(OpeningBalance); ok && c.TxID != OpeningTxID(o.PaymentAccountID) {
		return built{}, nil, fmt.Errorf("期初餘額的 TxID 要是 OpeningTxID(%q)，收到 %s", o.PaymentAccountID, c.TxID)
	}
	b, err := build(c.Entry, u)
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

// editTransaction 把 before（記憶體帳本中的目標交易）改成 entry 的內容。
func editTransaction(commit *Commit, before StoredTransaction, entry Entry, u usable, a audit) (func(), error) {
	if err := checkNotDeleted(before); err != nil {
		return nil, err
	}
	// 先擋下種類互改，再檢查其他欄位，和舊 TS 的 resolveFields 相同。
	if err := checkKindKept(Kind(before.Kind), entry); err != nil {
		return nil, err
	}
	// 原本的內容只從輸入解碼，不從分錄反推。
	oldEntry, err := Decode(before)
	if err != nil {
		return nil, err
	}
	if err := checkAccountKept(before.ID, oldEntry, entry); err != nil {
		return nil, err
	}
	u.kept, u.editing = keptOf(oldEntry), before.ID
	b, err := build(entry, u)
	if err != nil {
		return nil, err
	}
	// 重算出的差額是 0 時，這筆盤點沒有意義，直接刪除（GLOSSARY「現金盤點」）。
	if b.empty {
		return deleteTransaction(commit, before, audit{reasonDelete, a.actor, a.at})
	}
	old, err := before.snapshot(oldEntry, u.PaymentAccounts)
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
	after := e.kind()
	// 支出和收入可以互改：比較時當成同一種。
	if before == KindIncome {
		before = KindExpense
	}
	if after == KindIncome {
		after = KindExpense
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
