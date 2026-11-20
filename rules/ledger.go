package rules

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// 記憶體帳本（Ledger）：呼叫方讀到的帳本，可以只有一部分。內容是設定、1 組交易（依 id）和帳本版本號，
// 並記錄哪些幣別和哪些付款帳戶的交易是完整的。GLOSSARY 的「帳本」仍指使用者的整本帳。
//
// 用法（同步套件）：
//  1. 用 NewLedger 放進設定，用 WithTransactions、WithCurrency、WithAccount 放進讀到的交易。
//     每次都帶那次讀取的帳本版本號：和記憶體帳本的不同時回傳 *LedgerVersionError。
//  2. 用 Assemble 組裝。回傳 *MissingError 時照清單補讀，再組裝。
//  3. Worker 回 200 後用 Apply 套用送出，帳本版本號換成 200 回應的版本號。409 時不套用。
//
// Ledger 是值：With 開頭的方法和 Apply 回傳新的記憶體帳本，不改原本的。

// Settings 是記憶體帳本的設定：全部的付款帳戶、主類別（包含封存的）、子類別、標籤和店家。
// 交易用到的付款帳戶或子類別不在其中時，組裝回傳 *InputError。
type Settings struct {
	PaymentAccounts []PaymentAccount
	Subcategories   []Subcategory
	Categories      []Category
	Tags            []Tag
	Merchants       []Merchant
}

// Ledger 是記憶體帳本，見上面的說明。零值是帳本版本號 0、沒有設定和交易的帳本。
type Ledger struct {
	version  int
	settings Settings
	txs      map[string]StoredTransaction
	// currencies 和 accounts 是交易完整的幣別和付款帳戶：記在上面的交易全部在 txs 中。
	currencies map[string]bool
	accounts   map[string]bool
}

// NewLedger 是帳本版本號 version、設定 s、還沒有交易的記憶體帳本。
func NewLedger(version int, s Settings) Ledger {
	return Ledger{version: version, settings: s, txs: map[string]StoredTransaction{}, currencies: map[string]bool{}, accounts: map[string]bool{}}
}

// Version 是記憶體帳本的帳本版本號：送出時放進 ledgerVersion。
func (l Ledger) Version() int { return l.version }

func (l Ledger) clone() Ledger {
	n := l
	n.txs, n.currencies, n.accounts = maps.Clone(l.txs), maps.Clone(l.currencies), maps.Clone(l.accounts)
	if n.txs == nil {
		n.txs = map[string]StoredTransaction{}
	}
	if n.currencies == nil {
		n.currencies = map[string]bool{}
	}
	if n.accounts == nil {
		n.accounts = map[string]bool{}
	}
	return n
}

// with 放進帳本版本號 version 的讀取 txs。同一筆交易已經在帳本中時換成讀到的。
func (l Ledger) with(version int, txs []StoredTransaction) (Ledger, error) {
	if version != l.version {
		return Ledger{}, &LedgerVersionError{Ledger: l.version, Read: version}
	}
	n := l.clone()
	for _, t := range txs {
		n.txs[t.ID] = t
	}
	return n, nil
}

// WithTransactions 放進依 id 讀到的交易（包含已刪除的）。這些交易所在的幣別和帳戶不因此變成完整。
func (l Ledger) WithTransactions(version int, txs []StoredTransaction) (Ledger, error) {
	return l.with(version, txs)
}

// WithCurrency 放進依幣別讀到的外幣交易：記在 currency 外幣帳戶上、沒有刪除的全部交易，每筆帶全部分錄
// （api-examples/fx-transactions-200.json）。之後這個幣別是完整的。這個幣別沒有交易時放進 0 筆。
func (l Ledger) WithCurrency(version int, currency string, txs []StoredTransaction) (Ledger, error) {
	n, err := l.with(version, txs)
	if err == nil {
		n.currencies[currency] = true
	}
	return n, err
}

// WithAccount 放進依付款帳戶讀到的交易：記在 accountID 上、沒有刪除的全部交易，每筆帶全部分錄
// （api-examples/account-transactions-200.json）。之後這個帳戶是完整的。這個帳戶沒有交易時放進 0 筆。
func (l Ledger) WithAccount(version int, accountID string, txs []StoredTransaction) (Ledger, error) {
	n, err := l.with(version, txs)
	if err == nil {
		n.accounts[accountID] = true
	}
	return n, err
}

// Apply 把 Worker 回 200 的送出 c 放進記憶體帳本，回傳新的記憶體帳本。沒有計算：交易列、分錄和設定照送出的內容放進去。
// 交易的版本照 Worker 的做法：新增的是 1，修改和刪除的目標交易加 1，連帶交易和補算的交易不變。
// 原本完整的幣別和帳戶仍然完整。帳本版本號換成 200 回應的 version。
func (l Ledger) Apply(c Commit, version int) Ledger {
	n := l.clone()
	n.version = version
	targets := map[string]*int{}
	for _, t := range c.Targets {
		targets[t.TxID] = t.Version
	}
	postings := map[string][]StoredPosting{}
	for _, p := range c.Rows.Postings {
		postings[p.TxID] = append(postings[p.TxID], StoredPosting{
			PaymentAccountID: p.PaymentAccountID, SubcategoryID: p.SubcategoryID, Amount: p.Amount,
			OrigCurrency: p.OrigCurrency, OrigAmount: p.OrigAmount, FxRate: p.FxRate, IsEstimate: p.IsEstimate,
		})
	}
	for _, row := range c.Rows.Transactions {
		old := n.txs[row.ID]
		t := StoredTransaction{TransactionRow: row, Version: old.Version, Postings: postings[row.ID]}
		if v, ok := targets[row.ID]; ok {
			t.Version = 1
			if v != nil {
				t.Version = *v + 1
			}
		}
		// 沒有刪除的交易列，分錄依交易整組取代：沒有送分錄時是 0 筆（差額是 0 的現金盤點）。
		// 刪除不送分錄：分錄留在 D1，讀取時依 deleted_at 排除。
		if row.DeletedAt != nil {
			t.Postings = old.Postings
		}
		n.txs[row.ID] = t
	}
	n.settings = applySettings(l.settings, c.Rows)
	return n
}

// applySettings 是設定 s 套用送出的帳戶、主類別、子類別、標籤和店家的列後的設定。
func applySettings(s Settings, r Rows) Settings {
	for _, a := range r.PaymentAccounts {
		s.PaymentAccounts = upsert(s.PaymentAccounts, PaymentAccount{
			ID: a.ID, Name: a.Name, Currency: a.Currency, IsCash: a.IsCash, Icon: deref(a.Icon), SortOrder: a.SortOrder, Archived: a.Archived,
		}, func(x PaymentAccount) string { return x.ID })
	}
	for _, c := range r.Categories {
		s.Categories = upsert(s.Categories, Category{
			ID: c.ID, Kind: c.Kind, Name: c.Name, Icon: deref(c.Icon), Color: deref(c.Color), SortOrder: c.SortOrder, Archived: c.Archived,
		}, func(x Category) string { return x.ID })
	}
	for _, sub := range r.Subcategories {
		// 子類別的種類不存在列裡：跟著主類別。
		category, _ := find(s.Categories, func(c Category) bool { return c.ID == sub.CategoryID })
		s.Subcategories = upsert(s.Subcategories, Subcategory{
			ID: sub.ID, CategoryID: sub.CategoryID, Kind: category.Kind, Name: sub.Name, Icon: deref(sub.Icon), Color: deref(sub.Color),
			SortOrder: sub.SortOrder, IsSystem: sub.IsSystem, Archived: sub.Archived,
		}, func(x Subcategory) string { return x.ID })
	}
	for _, t := range r.Tags {
		s.Tags = upsert(s.Tags, Tag(t), func(x Tag) string { return x.ID })
	}
	for _, m := range r.Merchants {
		s.Merchants = upsert(s.Merchants, Merchant{ID: m.ID, Name: m.Name, Last: Prefill{
			SubcategoryID: deref(m.LastSubcategoryID), PaymentAccountID: deref(m.LastPaymentAccountID), Item: deref(m.LastItem),
		}}, func(x Merchant) string { return x.ID })
	}
	return s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// BookBalance 是付款帳戶 accountID 在 date 當天結束時的帳上餘額，APP 用它在送出前顯示差額。
// 台幣帳戶是台幣金額，外幣帳戶是原幣餘額（百分之一單位）。帳戶有期初餘額時，只算開帳日當天和之後的分錄（ADR-0009）。
// exclude 是不算進去的交易：修改盤點時是那筆盤點自己，新增時是空字串。
// 這個帳戶的交易不完整時回傳 *MissingError。
func (l Ledger) BookBalance(accountID, date, exclude string) (int64, error) {
	opening, ok := l.openingOf(accountID)
	if !ok {
		return 0, &MissingError{Items: []MissingItem{{Kind: MissingAccount, ID: accountID}}}
	}
	var balance int64
	for _, t := range l.live() {
		if t.ID == exclude || t.Date > date || t.Date < opening {
			continue
		}
		for _, p := range t.Postings {
			if p.PaymentAccountID != nil && *p.PaymentAccountID == accountID {
				balance += p.side()
			}
		}
	}
	return balance, nil
}

// FxPool 是一個幣別的池：全部外幣帳戶合起來的原幣餘額（百分之一單位）和台幣成本。
// 換匯成本是 Cost ÷ (Balance / 100)：1 單位外幣的台幣。
type FxPool struct {
	Balance int64
	Cost    int64
}

// FxCost 是幣別 currency 在 date 當天結束時的池：重放這個幣別到那天為止的交易（ADR-0011）。
// 池的原幣餘額和台幣成本都不是負數：這個幣別所有帳戶的原幣餘額加總是負數時，池是 0，負的部分是未補足。
// 早於外幣帳戶開帳日的交易不算，待補算的外幣收入還沒進池。這個幣別的交易不完整時回傳 *MissingError。
func (l Ledger) FxCost(currency, date string) (FxPool, error) {
	if !l.currencies[currency] {
		return FxPool{}, &MissingError{Items: []MissingItem{{Kind: MissingCurrency, ID: currency}}}
	}
	accounts := accountsByID(l.settings)
	entries := map[string]Entry{}
	var txs []replayTx
	for _, t := range l.live() {
		e, err := Decode(t)
		if err != nil {
			return FxPool{}, err
		}
		entries[t.ID] = e
		if t.Date > date || !slices.ContainsFunc(accountsOf(e), func(id string) bool { return accounts[id].Currency == currency }) {
			continue
		}
		txs = append(txs, replayTx{row: t.TransactionRow, entry: e, rate: marketRateOf(t)})
	}
	_, state, err := walk(txs, l.settings, Rates{}, openingsOf(entries), nil)
	if err != nil {
		return FxPool{}, err
	}
	p := state.poolOf(currency)
	return FxPool{Balance: p.balance, Cost: p.cost}, nil
}

// live 是帳本中沒有刪除的交易，依 id 排序：結果不依 map 的順序。
func (l Ledger) live() []StoredTransaction {
	ids := slices.Sorted(maps.Keys(l.txs))
	out := make([]StoredTransaction, 0, len(ids))
	for _, id := range ids {
		if t := l.txs[id]; t.DeletedAt == nil {
			out = append(out, t)
		}
	}
	return out
}

// openingDate 是付款帳戶 accountID 的開帳日：它的期初餘額（OpeningTxID）的交易日。帳本中沒有時是空字串。
func (l Ledger) openingDate(accountID string) string {
	if t, ok := l.txs[OpeningTxID(accountID)]; ok && t.DeletedAt == nil {
		return t.Date
	}
	return ""
}

// openingOf 是付款帳戶 accountID 的開帳日，和這個帳戶的交易是不是完整的：不完整時不知道開帳日。
func (l Ledger) openingOf(accountID string) (string, bool) {
	if !l.accounts[accountID] {
		return "", false
	}
	return l.openingDate(accountID), true
}

// missing 收集組裝中缺少的幣別、帳戶和市場匯率：組裝走完能確定的部分後，一次回報這一輪的全部項目。
type missing struct {
	currencies, accounts map[string]bool
	// rates 是缺少的市場匯率 → 是不是必要的。同一天既必要又可省略時是必要。
	rates map[RateDay]bool
	// unavailable 是呼叫方回報取不到的必要市場匯率：有的時候這次操作失敗。
	unavailable []RateDay
}

// required 是必要的市場匯率 d：呼叫方帶的匯率。沒有帶時回傳 nil，並記成缺少（必要）或取不到。
func (m *missing) required(rates Rates, d RateDay) *int64 {
	if rate := rates.lookup(d); rate != nil {
		return rate
	}
	if !rates.unavailable(d) {
		m.rate(d, true)
	} else if !slices.Contains(m.unavailable, d) {
		m.unavailable = append(m.unavailable, d)
	}
	return nil
}

func (m *missing) rate(d RateDay, required bool) {
	if m.rates == nil {
		m.rates = map[RateDay]bool{}
	}
	m.rates[d] = m.rates[d] || required
}

func (m *missing) currency(c string) {
	if m.currencies == nil {
		m.currencies = map[string]bool{}
	}
	m.currencies[c] = true
}

func (m *missing) account(id string) {
	if m.accounts == nil {
		m.accounts = map[string]bool{}
	}
	m.accounts[id] = true
}

// err 是收集到的項目：幣別、帳戶、市場匯率，各依代碼（市場匯率依幣別、再依交易日）排序。沒有缺少時是 nil。
// 有必要的市場匯率取不到時，回傳 CodeMarketRateUnavailable 的 *InputError：補讀也無法完成這次操作。
func (m *missing) err() error {
	if len(m.unavailable) > 0 {
		return rateUnavailable(m.unavailable)
	}
	var items []MissingItem
	for _, c := range slices.Sorted(maps.Keys(m.currencies)) {
		items = append(items, MissingItem{Kind: MissingCurrency, ID: c})
	}
	for _, a := range slices.Sorted(maps.Keys(m.accounts)) {
		items = append(items, MissingItem{Kind: MissingAccount, ID: a})
	}
	days := slices.SortedFunc(maps.Keys(m.rates), func(a, b RateDay) int {
		if a.Currency != b.Currency {
			return strings.Compare(a.Currency, b.Currency)
		}
		return strings.Compare(a.Date, b.Date)
	})
	for _, d := range days {
		items = append(items, MissingItem{Kind: MissingMarketRate, ID: d.Currency, Date: d.Date, Required: m.rates[d]})
	}
	if len(items) == 0 {
		return nil
	}
	return &MissingError{Items: items}
}

// AssembleInput 是組裝的輸入。
type AssembleInput struct {
	Changes []Change
	// Now 是今天的日期和時間，用來寫建立、修改、刪除和稽核紀錄的時間。
	Now   time.Time
	Rates Rates
	// Actor 是操作的裝置，例如 "iphone"、"windows"，寫進稽核紀錄。
	Actor string
}
