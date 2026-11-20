// Package rules 是 Kuramai 的規則套件：把使用者的修改算成要送出的內容。
//
// 套件不做 I/O：不讀時鐘、不連網路、不讀檔案、不碰資料庫。
// 今天的日期、匯率和讀到的帳本（記憶體帳本，Ledger）都由呼叫的一方傳入，所以結果只由輸入決定（ADR-0008）。
package rules

import (
	"encoding/json"
	"fmt"
	"time"
)

// HomeCurrency 是台幣。
const HomeCurrency = "TWD"

// Change 是使用者的一個修改。
type Change interface {
	change()
}

// NewTransaction 是新增一筆交易。Entry 是交易的內容。
// CreatedAt 是建立時間：使用者按下儲存的時間，由呼叫方傳入，不是送出的時間。同一天的交易依建立時間、再依 id 排序（見 replay.go 的 walk）。
type NewTransaction struct {
	TxID      string
	Entry     Entry
	CreatedAt time.Time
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
// 連帶交易（不在 targets，重放後結果變了）的交易列照讀到的內容送出，只換「待補算」：Worker 對它只寫輸入和「待補算」。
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
	TxID             string  `json:"tx_id"`
	PaymentAccountID *string `json:"payment_account_id"`
	SubcategoryID    *string `json:"subcategory_id"`
	Amount           int64   `json:"amount"`
	OrigCurrency     *string `json:"orig_currency"`
	OrigAmount       *int64  `json:"orig_amount"`
	FxRate           *int64  `json:"fx_rate"`
	IsEstimate       bool    `json:"is_estimate"`
}

// Assemble 把使用者的修改組成要送出的 targets 和 rows（組裝）。記憶體帳本不變：收到 200 後用 Apply 套用。
// 回傳的錯誤見 errors.go：缺少內容時是 *MissingError，第 1 輪列出不在記憶體帳本的目標交易，第 2 輪列出幣別和帳戶。
//
// 組裝是「改輸入 + 重放 + 比對」（ADR-0013）：
//  1. 依修改的順序逐個檢查，放進記憶體帳本的輸入（交易列）。後面的修改看得到前面的修改套用後的設定。
//  2. 重放 1 次：只重放目標交易送出前和送出後碰到的幣別和現金帳戶（replayChanges）。
//  3. 和原本的結果比對：結果不同的其他交易是連帶交易。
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
	rates := in.Rates
	// set 是目前為止的設定：帳戶、分類、標籤的修改套用後更新它，後面的修改看得到（見 settings.go）。
	set := l.settings
	settingsChanges := settings{commit: &commit, set: &set, at: stamp, seen: map[string]bool{}}
	// work 是組裝中的記憶體帳本：修改依序放進它的輸入，重放再算出結果。
	work := l.clone()
	check := func() usable { return usable{Settings: set, openings: work.openingOf} }
	var steps []step
	for _, c := range in.Changes {
		var err error
		switch c := c.(type) {
		case NewTransaction:
			created := c.CreatedAt.UTC().Format(time.RFC3339)
			// 新交易的市場匯率是呼叫方帶的。
			u := check()
			day, fresh := marketDayOf(c.Entry, accountsByID(set))
			if fresh {
				u.rate = rates.lookup(day)
			}
			var b built
			if b, err = checkNew(c, u); err == nil {
				work.txs[c.TxID] = StoredTransaction{TransactionRow: b.row(c.TxID, created, created)}
				steps = append(steps, step{op: opNew, id: c.TxID, created: created, day: day, fresh: fresh})
				// 只有新增的交易更新店家的偏好：修改的可能是幾個月前的交易，例如補備註，不是「上次」。
				settingsChanges.useMerchant(b)
			}
		case EditTransaction:
			before := l.txs[c.TxID]
			var e edited
			if e, err = checkEdit(before, c.Entry, check(), rates); err == nil {
				work.txs[c.TxID] = StoredTransaction{TransactionRow: e.b.row(c.TxID, before.CreatedAt, stamp), Version: before.Version}
				steps = append(steps, step{op: opEdit, id: c.TxID, before: before, old: e.old, day: e.day, fresh: e.fresh})
			}
		case DeleteTransaction:
			before := l.txs[c.TxID]
			if err = checkDelete(before); err == nil {
				row := before.TransactionRow
				row.UpdatedAt, row.DeletedAt = stamp, &stamp
				work.txs[c.TxID] = StoredTransaction{TransactionRow: row, Version: before.Version, Postings: before.Postings}
				steps = append(steps, step{op: opDelete, id: c.TxID, before: before})
			}
		case FillEstimate:
			before := l.txs[c.TxID]
			if err = checkNotDeleted(before); err == nil {
				steps = append(steps, step{op: opFill, id: c.TxID, before: before})
			}
		default:
			err = settingsChanges.apply(c)
		}
		if err != nil {
			return Commit{}, err
		}
	}
	commit.Rows.Merchants = settingsChanges.merchantRows()
	results, err := work.replayChanges(l, steps, set, rates)
	if err != nil {
		return Commit{}, err
	}
	result := map[string]built{}
	for _, r := range results {
		result[r.id] = r.b
	}
	auditFor := func(reason string) audit { return audit{reason, in.Actor, stamp} }
	sent := map[string]bool{}
	for _, s := range steps {
		sent[s.id] = true
		b := result[s.id]
		switch s.op {
		case opNew:
			commit.Targets = append(commit.Targets, Target{TxID: s.id, Version: nil})
			commit.Rows.Transactions = append(commit.Rows.Transactions, b.row(s.id, s.created, s.created))
			commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(s.id)...)
			commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(s.id, nil, b.finalSnapshot(commit, s.id), auditFor(reasonNew))...)
		case opEdit:
			old, err := s.before.snapshot(s.old, set.PaymentAccounts)
			if err != nil {
				return Commit{}, err
			}
			commit.Targets = append(commit.Targets, targetOf(s.before))
			commit.Rows.Transactions = append(commit.Rows.Transactions, b.row(s.id, s.before.CreatedAt, stamp))
			// 分錄依交易整組取代：送出新的一組，Worker 刪掉舊的。
			commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(s.id)...)
			commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(s.id, old, b.finalSnapshot(commit, s.id), auditFor(reasonEdit))...)
		case opDelete:
			deleteInto(&commit, s.before, auditFor(reasonDelete))
		case opFill:
			addRevalued(&commit, s.before, b, auditFor(reasonFill))
		}
	}
	// 連帶交易：重放採用、不是這次修改的交易中，結果和原本不同的，依重放的順序。
	for _, r := range results {
		if !sent[r.id] {
			addRevalued(&commit, l.txs[r.id], r.b, auditFor(reasonFxCost))
		}
	}
	return commit, nil
}

// stepOp 是交易的修改的種類。
type stepOp int

const (
	opNew stepOp = iota
	opEdit
	opDelete
	opFill
)

// step 是組裝中 1 個交易的修改，依修改的順序：重放後依它組出送出的內容。
type step struct {
	op stepOp
	id string
	// created 是新增的交易的建立時間。
	created string
	// before 是修改、刪除、補算的交易在記憶體帳本中的內容，old 是修改的交易原本的內容（解碼出的）。
	before StoredTransaction
	old    Entry
	// day 是新增或修改後的交易的市場匯率的（幣別, 交易日）。fresh：市場匯率換成呼叫方帶的（新交易、改了交易日或幣別），
	// 是可省略的項目。
	day   RateDay
	fresh bool
}

// replayChanges 是組裝的第 2 步：重放目標交易送出前和送出後碰到的幣別和現金帳戶，回傳採用的結果（依重放的順序）。
// w 是放進修改後的記憶體帳本，l 是原本的。範圍內的幣別或帳戶在記憶體帳本中不完整、或缺少新交易和補算的市場匯率時，
// 回傳 *MissingError（第 2 輪）；連帶交易缺少市場匯率時，重放回傳第 3 輪（見 walk）。
// 重放的交易是範圍內的全部交易，和目標交易、補算的交易。不依賴狀態的交易只在自己是目標交易時採用（見 walk）。
func (w Ledger) replayChanges(l Ledger, steps []step, set Settings, rates Rates) ([]walked, error) {
	accounts := accountsByID(set)
	sc := &scope{currencies: map[string]bool{}, accounts: map[string]bool{}}
	touch := func(e Entry) {
		for _, id := range accountsOf(e) {
			a := accounts[id]
			if a.Currency != "" && a.Currency != HomeCurrency {
				sc.currencies[a.Currency] = true
			}
			if a.IsCash {
				sc.accounts[id] = true
			}
		}
	}
	need := &missing{}
	var unavailable []RateDay
	// fresh 是市場匯率換成呼叫方帶的交易：它們不再問（ask）。filled 是補算的交易的市場匯率。
	adopt, target, fresh, filled := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]*int64{}
	for _, s := range steps {
		if s.op != opNew {
			old := s.old
			if old == nil {
				var err error
				if old, err = Decode(s.before); err != nil {
					return nil, err
				}
			}
			touch(old)
			// 補算待補算的交易：市場匯率是必要的項目。
			if day, ok := marketDayOf(old, accounts); ok && s.op == opFill && s.before.PendingFill {
				switch rate := rates.lookup(day); {
				case rate != nil:
					filled[s.id] = rate
				case rates.unavailable(day):
					unavailable = append(unavailable, day)
				default:
					need.rate(day, true)
				}
			}
		}
		// 新交易、改了交易日或幣別的交易：市場匯率是可省略的項目。
		if s.fresh {
			fresh[s.id] = true
			if rates.lookup(s.day) == nil && !rates.unavailable(s.day) {
				need.rate(s.day, false)
			}
		}
		if s.op == opNew || s.op == opEdit {
			e, err := Decode(w.txs[s.id])
			if err != nil {
				return nil, err
			}
			touch(e)
			target[s.id] = true
		}
		if s.op != opDelete {
			adopt[s.id] = true
		}
	}
	if len(unavailable) > 0 {
		return nil, rateUnavailable(unavailable)
	}
	for c := range sc.currencies {
		if !l.currencies[c] {
			need.currency(c)
		}
	}
	for a := range sc.accounts {
		if !l.accounts[a] {
			need.account(a)
		}
	}
	if err := need.err(); err != nil {
		return nil, err
	}
	// 範圍內的幣別的外幣現金帳戶也在範圍內：幣別完整時，記在它上面的交易都在記憶體帳本中，帳上餘額算得出來。
	// 那個帳戶上的現金盤點讀池和帳上餘額，池改變時它才會重算。
	for _, a := range set.PaymentAccounts {
		if a.IsCash && sc.currencies[a.Currency] {
			sc.accounts[a.ID] = true
		}
	}
	entries := map[string]Entry{}
	var txs []replayTx
	for _, t := range w.live() {
		e, err := Decode(t)
		if err != nil {
			return nil, err
		}
		entries[t.ID] = e
		if !adopt[t.ID] && !sc.touches(e, accounts) {
			continue
		}
		rate := marketRateOf(t)
		if r, ok := filled[t.ID]; ok {
			rate = r
		}
		// 原本是待補算的交易維持待補算：呼叫方帶的匯率只用在新交易、改了交易日或幣別的交易、補算。
		ask := !fresh[t.ID] && !l.txs[t.ID].PendingFill
		txs = append(txs, replayTx{row: t.TransactionRow, entry: e, adopt: adopt[t.ID], target: target[t.ID], rate: rate, ask: ask})
	}
	return walk(txs, set, rates, openingsOf(entries), sc)
}

// touches：內容 e 記在範圍內的幣別的外幣帳戶上，或範圍內的現金帳戶上。
func (s *scope) touches(e Entry, accounts map[string]PaymentAccount) bool {
	for _, id := range accountsOf(e) {
		if a := accounts[id]; s.currencies[a.Currency] || s.accounts[id] {
			return true
		}
	}
	return false
}

// addRevalued 把重放後結果變了的交易（連帶交易、補算的交易）放進送出：它不是目標交易，Worker 不改它的版本。
// 交易列照讀到的內容，只換「待補算」和補上的市場匯率：Worker 對它只寫輸入和「待補算」。分錄整組換成重放的。
// 結果和市場匯率都沒變時不送。
func addRevalued(commit *Commit, before StoredTransaction, b built, a audit) {
	after := b.stored(before.ID, before.CreatedAt, before.UpdatedAt, before.Version)
	rated := !samePtr(marketRateOf(before), b.rate)
	if sameResult(before, after) && !rated {
		return
	}
	row := before.TransactionRow
	row.PendingFill = after.PendingFill
	if rated {
		row.Input = after.Input
	}
	commit.Rows.Transactions = append(commit.Rows.Transactions, row)
	commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(before.ID)...)
	if Kind(before.Kind) == KindCashCount {
		commit.Rows.AuditLog = append(commit.Rows.AuditLog, recountAudit(before, after, a)...)
	}
	commit.Rows.AuditLog = append(commit.Rows.AuditLog, revaluedAudit(before, after, a)...)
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

// checkNew 檢查新增的交易，回傳它檢查時的結果：交易列的輸入和欄位。分錄由重放算出。
func checkNew(c NewTransaction, u usable) (built, error) {
	if c.CreatedAt.IsZero() {
		return built{}, fmt.Errorf("新增的交易 %s 沒有建立時間（CreatedAt）", c.TxID)
	}
	if o, ok := c.Entry.(OpeningBalance); ok && c.TxID != OpeningTxID(o.PaymentAccountID) {
		return built{}, fmt.Errorf("期初餘額的 TxID 要是 OpeningTxID(%q)，收到 %s", o.PaymentAccountID, c.TxID)
	}
	return build(c.Entry, u)
}

// edited 是檢查過的修改：檢查時的結果 b、before 原本的內容 old，和修改後的市場匯率的（幣別, 交易日）。
// fresh：改了交易日或幣別，市場匯率換成呼叫方帶的。
type edited struct {
	b     built
	old   Entry
	day   RateDay
	fresh bool
}

// checkEdit 檢查把 before（記憶體帳本中的目標交易）改成 entry 的內容。
// 市場匯率：改了交易日或幣別時換成呼叫方帶的（rates），否則沿用輸入裡的，不換成較新的。
func checkEdit(before StoredTransaction, entry Entry, u usable, rates Rates) (edited, error) {
	if err := checkNotDeleted(before); err != nil {
		return edited{}, err
	}
	// 先擋下種類互改，再檢查其他欄位，和舊 TS 的 resolveFields 相同。
	if err := checkKindKept(Kind(before.Kind), entry); err != nil {
		return edited{}, err
	}
	// 原本的內容只從輸入解碼，不從分錄反推。
	old, err := Decode(before)
	if err != nil {
		return edited{}, err
	}
	if err := checkAccountKept(before.ID, old, entry); err != nil {
		return edited{}, err
	}
	u.kept = keptOf(old)
	accounts := accountsByID(u.Settings)
	oldDay, hadDay := marketDayOf(old, accounts)
	day, hasDay := marketDayOf(entry, accounts)
	fresh := hasDay && (!hadDay || oldDay != day)
	switch {
	case fresh:
		u.rate = rates.lookup(day)
	case hasDay:
		u.rate = marketRateOf(before)
	}
	b, err := build(entry, u)
	return edited{b: b, old: old, day: day, fresh: fresh}, err
}

// checkDelete 檢查刪除 before：已刪除的交易和期初餘額不能刪除。
func checkDelete(before StoredTransaction) error {
	if err := checkNotDeleted(before); err != nil {
		return err
	}
	if Kind(before.Kind) == KindOpeningBalance {
		return inputError(CodeNotDeletable, "期初餘額不能刪除，要歸零時把金額改成 0")
	}
	return nil
}

// deleteInto 把軟刪除 before 放進送出：交易列照舊，只填 deleted_at。分錄不送，留在 D1，讀取時依 deleted_at 排除。
func deleteInto(commit *Commit, before StoredTransaction, a audit) {
	commit.Targets = append(commit.Targets, targetOf(before))
	row := before.TransactionRow
	row.UpdatedAt, row.DeletedAt = a.at, &a.at
	commit.Rows.Transactions = append(commit.Rows.Transactions, row)
	// 刪除只記一列：deletedAt 從沒有值變成刪除的時間。
	deletedAt := jsonOf(a.at)
	commit.Rows.AuditLog = append(commit.Rows.AuditLog, a.row(before.ID, "deletedAt", nil, &deletedAt))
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
	ids := accountsOf(old)
	switch e := old.(type) {
	case Expense:
		ids = append(ids, e.SubcategoryID)
	case Income:
		ids = append(ids, e.SubcategoryID)
	}
	kept := map[string]bool{}
	for _, id := range ids {
		kept[id] = true
	}
	return kept
}

// accountsOf 是內容 e 記在上面的付款帳戶。
func accountsOf(e Entry) []string {
	switch e := e.(type) {
	case Expense:
		return []string{e.PaymentAccountID}
	case Income:
		return []string{e.PaymentAccountID}
	case Transfer:
		return []string{e.FromAccountID, e.ToAccountID}
	case CashCount:
		return []string{e.PaymentAccountID}
	case OpeningBalance:
		return []string{e.PaymentAccountID}
	}
	return nil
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
