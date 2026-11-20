package rules

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Kind 是交易種類（GLOSSARY「交易」）。
type Kind string

const (
	KindExpense  Kind = "expense"
	KindIncome   Kind = "income"
	KindTransfer Kind = "transfer"
	// KindCashCount 是現金盤點（GLOSSARY「現金盤點」），見 CashCount。
	KindCashCount Kind = "cash_count"
	// KindOpeningBalance 是期初餘額（GLOSSARY「期初餘額」），見 OpeningBalance。
	KindOpeningBalance Kind = "opening_balance"
)

// PaymentAccount 是呼叫方讀到的一個付款帳戶。IsCash 表示現金帳戶，否則是銀行帳戶。
type PaymentAccount struct {
	ID       string
	Name     string
	Currency string
	IsCash   bool
	// Icon 是圖示代號，空字串表示沒有。SortOrder 是帳戶頁和記帳頁的順序。
	Icon      string
	SortOrder int
	// Archived 的付款帳戶不出現在記帳頁，舊交易照常顯示。
	Archived bool
}

// Subcategory 是呼叫方讀到的一個子類別。Kind 是它所屬主類別的種類：支出或收入。
// IsSystem 表示系統子類別（例如「匯兌損益」）：由系統使用，不能封存，也不在記帳頁的可選清單中。
type Subcategory struct {
	ID         string
	CategoryID string
	Kind       Kind
	Name       string
	Icon       string // 空字串表示沒有
	Color      string // #rrggbb，空字串表示沒有
	SortOrder  int
	IsSystem   bool
	Archived   bool
}

// Entry 是一筆交易的內容：Expense、Income、Transfer、CashCount 或 OpeningBalance。
type Entry interface {
	// kind 是這種內容的交易種類，寫進交易列和輸入。
	kind() Kind
}

// Expense 是一筆支出的內容。
type Expense struct {
	Date string `json:"date"` // 交易日，YYYY-MM-DD
	// Item 是空字串時，用子類別名。
	Item string `json:"item"`
	// MerchantID 是店家，空字串表示沒有店家。
	MerchantID       string `json:"merchantId"`
	Note             string `json:"note"` // 選填，空字串表示沒填
	SubcategoryID    string `json:"subcategoryId"`
	PaymentAccountID string `json:"paymentAccountId"`
	// PaymentMethod 是空字串時，用付款帳戶允許的第一個付款方式（FitMethod）。
	PaymentMethod PaymentMethod `json:"paymentMethod"`
	// Amount 是原幣金額，正數。台幣是元，外幣是百分之一單位（50,000 日圓是 5,000,000）。
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	// HomeAmount 是從台幣銀行帳戶用電子支付付外幣時，App 顯示的實際台幣金額（GLOSSARY「電子支付」）。其他支出是 0。
	HomeAmount int64 `json:"homeAmount"`
}

// Income 是一筆收入的內容。收入沒有付款方式。PaymentAccountID 是存入帳戶。
type Income struct {
	Date             string `json:"date"`
	Item             string `json:"item"`
	MerchantID       string `json:"merchantId"`
	Note             string `json:"note"`
	SubcategoryID    string `json:"subcategoryId"`
	PaymentAccountID string `json:"paymentAccountId"`
	Amount           int64  `json:"amount"`
	Currency         string `json:"currency"`
}

// Transfer 是一筆轉帳的內容：錢在使用者自己的兩個付款帳戶之間移動。沒有子類別、付款方式和幣別：
// Amount 的幣別是轉出帳戶的幣別。兩個帳戶幣別不同時是兌換（GLOSSARY「兌換」），ToAmount 是換到的金額，
// 幣別是轉入帳戶的幣別；幣別相同時 ToAmount 是 0。外幣金額是百分之一單位。
type Transfer struct {
	Date string `json:"date"`
	Item string `json:"item"`
	// MerchantID 一定要是空字串：轉帳和兌換沒有店家。欄位留著，是為了擋下從支出切到轉帳時沒清掉的店家。
	MerchantID    string `json:"merchantId"`
	Note          string `json:"note"`
	FromAccountID string `json:"fromAccountId"`
	ToAccountID   string `json:"toAccountId"`
	Amount        int64  `json:"amount"`
	ToAmount      int64  `json:"toAmount"`
}

func (Expense) kind() Kind  { return KindExpense }
func (Income) kind() Kind   { return KindIncome }
func (Transfer) kind() Kind { return KindTransfer }

// built 是一筆交易內容算出的結果：交易列的欄位、分錄（tx_id 由呼叫的一方填）和稽核紀錄的快照。
type built struct {
	kind     Kind
	date     string
	item     string
	merchant *string
	// actual 是現金盤點的實際金額，其他交易是 nil。
	actual *int64
	// last 是支出或收入記在店家上的偏好（子類別、付款帳戶、品項），見 settings.useMerchant。
	last     Prefill
	note     *string
	method   *PaymentMethod
	postings []PostingRow
	snapshot snapshot
	// input 是交易列的輸入 JSON（見 input.go），不含市場匯率：row 加上 rate。
	input json.RawMessage
	rate  *int64
	// needsRate：金額需要交易日的市場匯率（估算）。pending：需要、但輸入裡沒有，是「待補算」。
	needsRate, pending bool
}

func (b built) row(txID, createdAt, updatedAt string) TransactionRow {
	return TransactionRow{
		ID:            txID,
		Kind:          string(b.kind),
		Date:          b.date,
		Item:          b.item,
		MerchantID:    b.merchant,
		Note:          b.note,
		PaymentMethod: b.method,
		ActualAmount:  b.actual,
		Input:         withMarketRate(b.input, b.rate),
		PendingFill:   b.pending,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}
}

func (b built) postingsOf(txID string) []PostingRow {
	out := make([]PostingRow, len(b.postings))
	for i, p := range b.postings {
		p.TxID = txID
		out[i] = p
	}
	return out
}

// build 檢查交易內容合不合規則，並算出結果。不合規則時回傳 *InputError。
// u.kept 是修改時交易原本記在上面的付款帳戶和子類別：它們封存了也可以留著，封存的帳戶和子類別上的舊交易才改得了。新增時是 nil。
// u.rate 是這筆交易的市場匯率，寫進輸入。待補算時，整筆的 fx_rate 是 null。
func build(e Entry, u usable) (built, error) {
	use := &rateUse{}
	u.use = use
	b, err := buildEntry(e, u)
	if err != nil {
		return b, err
	}
	b.rate = u.rate
	b.needsRate, b.pending = use.needed, use.needed && u.rate == nil
	if b.pending {
		for i := range b.postings {
			b.postings[i].FxRate = nil
		}
	}
	return b, nil
}

// rateUse 記編碼有沒有用到市場匯率。
type rateUse struct{ needed bool }

// market 是這筆交易的市場匯率，並記下金額需要它。沒有時回傳 false：台幣金額先記 0，交易是待補算。
func (u usable) market() (int64, bool) {
	if u.use != nil {
		u.use.needed = true
	}
	if u.rate == nil {
		return 0, false
	}
	return *u.rate, true
}

func buildEntry(e Entry, u usable) (built, error) {
	switch e := e.(type) {
	case Expense:
		return buildExpense(e, u)
	case Income:
		return buildIncome(e, u)
	case Transfer:
		return buildTransfer(e, u)
	case CashCount:
		return buildCashCount(e, u)
	case OpeningBalance:
		return buildOpening(e, u)
	default:
		return built{}, fmt.Errorf("不支援的交易內容：%T", e)
	}
}

// checkCommon 檢查每種交易都有的交易日和金額。
func checkCommon(date string, amount int64) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return inputError(CodeInvalidDate, "交易日必須是 YYYY-MM-DD 格式的日期")
	}
	if amount <= 0 {
		return inputError(CodeInvalidAmount, "金額必須大於 0")
	}
	return nil
}

// usable 是編碼一筆交易用到的內容。build 有 2 種用法：
//   - 檢查（state 是 nil）：組裝對這次的每個修改執行。交易可以記的付款帳戶和子類別是沒有封存的，加上 kept（修改時交易原本記在上面的）；
//     封存的主類別底下的子類別也算封存（GLOSSARY「封存」）。依狀態計算的金額先記 0，結果不用。
//   - 重放（state 不是 nil）：只編碼，不檢查封存和開帳日。依換匯成本的金額和現金盤點的差額讀 state。
//
// Settings 是這個修改看到的設定：前面的修改套用後的。rate 是這筆交易的市場匯率（見 market_rate.go），nil 是沒有。
// openings 是檢查現金盤點的盤點日用的開帳日（檢查時用）。
type usable struct {
	Settings
	kept     map[string]bool
	rate     *int64
	use      *rateUse
	state    *walkState
	openings func(accountID string) (string, bool)
}

func (u usable) paymentAccount(id string) (PaymentAccount, bool) {
	for _, a := range u.PaymentAccounts {
		if a.ID == id {
			return a, !a.Archived || u.kept[id] || u.state != nil
		}
	}
	return PaymentAccount{}, false
}

func (u usable) subcategoryArchived(s Subcategory) bool {
	if u.state != nil {
		return false
	}
	if s.Archived {
		return true
	}
	c, _ := find(u.Categories, func(c Category) bool { return c.ID == s.CategoryID })
	return c.Archived
}

// checkSubcategory：支出記在支出子類別上，收入記在收入子類別上。
func (u usable) checkSubcategory(kind Kind, id string) (Subcategory, error) {
	for _, s := range u.Subcategories {
		if s.ID == id && s.Kind == kind && (!u.subcategoryArchived(s) || u.kept[id]) {
			return s, nil
		}
	}
	if kind == KindIncome {
		return Subcategory{}, inputError(CodeInvalidSubcategory, "收入必須記在一個收入子類別上")
	}
	return Subcategory{}, inputError(CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

// categorized 是支出或收入檢查過的付款帳戶和子類別，和台幣金額怎麼來。
type categorized struct {
	account     PaymentAccount
	subcategory Subcategory
	mode        EntryMode
}

// itemOf 是存進交易的品項：去掉前後空白，沒填時用子類別名（GLOSSARY「品項」）。
func (c categorized) itemOf(item string) string {
	if item = strings.TrimSpace(item); item != "" {
		return item
	}
	return c.subcategory.Name
}

// checkCategorized 檢查支出或收入，回傳付款帳戶和子類別。
func checkCategorized(kind Kind, date string, amount int64, subcategoryID, accountID, merchantID string, method PaymentMethod, currency string, h usable) (categorized, error) {
	if err := checkCommon(date, amount); err != nil {
		return categorized{}, err
	}
	subcategory, err := h.checkSubcategory(kind, subcategoryID)
	if err != nil {
		return categorized{}, err
	}
	if _, ok := merchantOf(h.Settings, merchantID); merchantID != "" && !ok {
		return categorized{}, inputError(CodeInvalidMerchant, "找不到這個店家")
	}
	account, ok := h.paymentAccount(accountID)
	if !ok {
		return categorized{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
	}
	rule, err := CategorizedRule(kind, account, method, currency)
	if err != nil {
		return categorized{}, err
	}
	return categorized{account, subcategory, rule.Mode}, nil
}

// atFxCost 把一組原幣的分錄（Amount 是帶正負號的原幣金額）的原幣金額移到 OrigAmount，台幣金額先記 0：
// 台幣金額由 spend、receive 或 moved 填入。
func atFxCost(currency string, postings []PostingRow) []PostingRow {
	for i := range postings {
		orig := postings[i].Amount
		postings[i].Amount, postings[i].OrigCurrency, postings[i].OrigAmount = 0, &currency, &orig
	}
	return postings
}

// atMarketRate 把一組台幣銀行帳戶上的外幣分錄（Amount 是帶正負號的原幣金額）改成估算金額（GLOSSARY「估算金額」）：
// 兩邊都記原幣金額，標成估算，fx_rate 是台幣金額 ÷ 原幣。台幣金額依絕對值四捨五入，正負兩邊一樣大，加總為 0。
// 沒有交易日的市場匯率時，台幣金額先記 0，fx_rate 是 null，由估算金額的補算（FillEstimate）補上。
func atMarketRate(currency string, postings []PostingRow, u usable) []PostingRow {
	rate, ok := u.market()
	for i := range postings {
		p := &postings[i]
		orig := p.Amount
		p.Amount, p.OrigCurrency, p.OrigAmount, p.IsEstimate = 0, &currency, &orig, true
		if ok {
			p.Amount = mulDivSigned(orig, rate, estimateDivisor)
			p.FxRate = rateOf(p.Amount, orig)
		}
	}
	return postings
}

func buildExpense(e Expense, h usable) (built, error) {
	c, err := checkCategorized(KindExpense, e.Date, e.Amount, e.SubcategoryID, e.PaymentAccountID, e.MerchantID, e.PaymentMethod, e.Currency, h)
	if err != nil {
		return built{}, err
	}
	paid := c.mode == ModePaid
	if paid && e.HomeAmount <= 0 {
		return built{}, inputError(CodeInvalidHomeAmount, "用電子支付付外幣時要帶 App 顯示的實際台幣金額")
	}
	if !paid && e.HomeAmount != 0 {
		return built{}, inputError(CodeInvalidHomeAmount, "只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額")
	}
	e.Item, e.Note = c.itemOf(e.Item), strings.TrimSpace(e.Note)
	e.PaymentMethod = FitMethod(c.account.IsCash, e.PaymentMethod)
	method := e.PaymentMethod
	// 子類別 +金額、付款帳戶 −金額，加總為 0。
	postings := []PostingRow{
		{SubcategoryID: &e.SubcategoryID, Amount: e.Amount},
		{PaymentAccountID: &e.PaymentAccountID, Amount: -e.Amount},
	}
	switch c.mode {
	case ModeFxCost:
		// 付款帳戶那筆是流出：依換匯成本，不夠的部分是未補足。
		counted := h.counted(e.PaymentAccountID, e.Date)
		postings = h.spend(e.Currency, e.Amount, counted, atFxCost(e.Currency, postings), pair(1))
	case ModeEstimate:
		postings = atMarketRate(e.Currency, postings, h)
	case ModePaid:
		// GLOSSARY「電子支付」：照 App 顯示的實際台幣金額記，匯率 = 台幣 ÷ 原幣；只有子類別那邊記原幣金額。
		postings = []PostingRow{
			{SubcategoryID: &e.SubcategoryID, Amount: e.HomeAmount, OrigCurrency: &e.Currency, OrigAmount: &e.Amount, FxRate: rateOf(e.HomeAmount, e.Amount)},
			{PaymentAccountID: &e.PaymentAccountID, Amount: -e.HomeAmount},
		}
	}
	return built{
		kind:     KindExpense,
		date:     e.Date,
		item:     e.Item,
		merchant: optional(e.MerchantID),
		last:     Prefill{SubcategoryID: e.SubcategoryID, PaymentAccountID: e.PaymentAccountID, Item: e.Item},
		note:     optional(e.Note),
		method:   &method,
		postings: postings,
		snapshot: expenseSnapshot(e),
		input:    encodeInput(e),
	}, nil
}

func buildIncome(e Income, h usable) (built, error) {
	c, err := checkCategorized(KindIncome, e.Date, e.Amount, e.SubcategoryID, e.PaymentAccountID, e.MerchantID, "", e.Currency, h)
	if err != nil {
		return built{}, err
	}
	e.Item, e.Note = c.itemOf(e.Item), strings.TrimSpace(e.Note)
	// 存入帳戶 +金額、收入子類別 −金額，加總為 0。
	postings := []PostingRow{
		{PaymentAccountID: &e.PaymentAccountID, Amount: e.Amount},
		{SubcategoryID: &e.SubcategoryID, Amount: -e.Amount},
	}
	switch c.mode {
	case ModeFxCost:
		// 外幣收入（退稅、利息）是流入來源，用交易日的市場匯率，不是估算（ADR-0011）。
		counted := h.counted(e.PaymentAccountID, e.Date)
		postings = h.receive(e.Currency, e.Amount, counted, atFxCost(e.Currency, postings), pair(0))
	case ModeEstimate:
		// 外幣存進台幣銀行帳戶，例如退稅退到簽帳金融卡。
		postings = atMarketRate(e.Currency, postings, h)
	}
	return built{
		kind:     KindIncome,
		date:     e.Date,
		item:     e.Item,
		merchant: optional(e.MerchantID),
		last:     Prefill{SubcategoryID: e.SubcategoryID, PaymentAccountID: e.PaymentAccountID, Item: e.Item},
		note:     optional(e.Note),
		postings: postings,
		snapshot: incomeSnapshot(e),
		input:    encodeInput(e),
	}, nil
}

func buildTransfer(e Transfer, h usable) (built, error) {
	if err := checkCommon(e.Date, e.Amount); err != nil {
		return built{}, err
	}
	// 在帳戶和幣別之前檢查：兌換（還不支援）有店家時也回這個原因。
	if e.MerchantID != "" {
		return built{}, inputError(CodeInvalidMerchant, "轉帳和兌換沒有店家")
	}
	// 同一個帳戶不用查帳戶就知道，先擋下：帳戶不存在時也回 SAME_ACCOUNT。
	if e.FromAccountID == e.ToAccountID {
		return built{}, sameAccount()
	}
	from, okFrom := h.paymentAccount(e.FromAccountID)
	to, okTo := h.paymentAccount(e.ToAccountID)
	if !okFrom || !okTo {
		return built{}, inputError(CodeInvalidPaymentAccount, "轉出和轉入都必須是付款帳戶")
	}
	rule, err := TransferRule(from, to)
	if err != nil {
		return built{}, err
	}
	if rule.Mode != ModeExchange && e.ToAmount != 0 {
		return built{}, inputError(CodeInvalidToAmount, "幣別相同的轉帳沒有換到的金額")
	}
	if rule.Mode == ModeExchange && e.ToAmount <= 0 {
		return built{}, inputError(CodeInvalidToAmount, fmt.Sprintf("轉出帳戶是 %s、轉入帳戶是 %s，兌換要帶換到的金額", from.Currency, to.Currency))
	}
	e.Item, e.Note = strings.TrimSpace(e.Item), strings.TrimSpace(e.Note)
	// 轉入帳戶 +金額、轉出帳戶 −金額，加總為 0。兩邊都是付款帳戶，不碰子類別。
	postings := []PostingRow{
		{PaymentAccountID: &e.ToAccountID, Amount: e.Amount},
		{PaymentAccountID: &e.FromAccountID, Amount: -e.Amount},
	}
	switch {
	case rule.Mode == ModeMoved:
		// 同幣別外幣帳戶之間：金額是原幣，不進出池（ADR-0011）。有換匯成本時用換匯成本，沒有時用市場匯率估算，
		// 等下一筆流入來源用它的匯率改寫。
		// 轉出帳戶的開帳日不晚於轉帳、轉入帳戶的晚於轉帳時，只有轉出那邊算進池，當成一般的流出：
		// 轉過去的錢已經算在轉入帳戶的期初餘額裡。反過來時只有轉入那邊算進池：有換匯成本時依換匯成本進池，
		// 換匯成本不變；沒有時用市場匯率估算、不進池，等下一筆流入來源改寫，改寫後進池（ADR-0011）。
		fromIn, toIn := h.counted(e.FromAccountID, e.Date), h.counted(e.ToAccountID, e.Date)
		postings = atFxCost(from.Currency, postings)
		switch {
		case fromIn && !toIn:
			postings = h.spend(from.Currency, e.Amount, true, postings, pair(1))
		case toIn && h.pool(from.Currency).balance <= 0:
			// 沒有換匯成本：用市場匯率估算，等下一筆流入來源改寫。
			postings = h.await(from.Currency, e.Amount, !fromIn, postings)
		default:
			v := h.moved(from.Currency, e.Amount)
			pair(0)(postings, v)
			// 走到這裡、只有轉入那邊算進池時，池有原幣餘額：v 依換匯成本，不是估算。
			if toIn && !fromIn {
				h.addInflow(from.Currency, e.Amount, v.amount)
			}
		}
	case rule.Mode == ModeExchange && from.Currency == HomeCurrency:
		// GLOSSARY「兌換」：台幣帳戶 −實付台幣，外幣帳戶 +同樣的台幣金額，原幣金額記換到的外幣。這筆是台幣金額固定的流入來源。
		postings[0].OrigCurrency, postings[0].OrigAmount, postings[0].FxRate = &to.Currency, &e.ToAmount, rateOf(e.Amount, e.ToAmount)
		if h.inPool(e.ToAccountID, e.Date) {
			h.addInflow(to.Currency, e.ToAmount, e.Amount)
		}
	case rule.Mode == ModeExchange:
		// 外幣換回台幣（ADR-0006）：台幣帳戶 +實收台幣，外幣帳戶依換匯成本扣，差額記在系統子類別「匯兌損益」，計入月支出。
		if _, ok := find(h.Subcategories, func(s Subcategory) bool { return s.ID == FxGainLossID }); !ok {
			return built{}, fmt.Errorf("找不到系統子類別「匯兌損益」（%s）", FxGainLossID)
		}
		// 外幣帳戶那筆是流出：依換匯成本，不夠的部分是未補足。
		gainLoss, orig := FxGainLossID, -e.Amount
		counted := h.counted(e.FromAccountID, e.Date)
		postings = []PostingRow{
			{PaymentAccountID: &e.ToAccountID, Amount: e.ToAmount},
			{PaymentAccountID: &e.FromAccountID, OrigCurrency: &from.Currency, OrigAmount: &orig},
			{SubcategoryID: &gainLoss},
		}
		postings = h.spend(from.Currency, e.Amount, counted, postings, exchangedBack(e.ToAmount))
	}
	return built{
		kind:     KindTransfer,
		date:     e.Date,
		item:     e.Item,
		note:     optional(e.Note),
		postings: postings,
		snapshot: transferSnapshot(e),
		input:    encodeInput(e),
	}, nil
}

// exchangedBack 是外幣換回台幣的 setter：外幣帳戶那筆（第 2 筆）記 v，匯兌損益（第 3 筆）是實收台幣 toAmount 和它的差額。
func exchangedBack(toAmount int64) setter {
	return func(postings []PostingRow, v fxValue) {
		postings[1].Amount, postings[1].FxRate, postings[1].IsEstimate = v.amount, v.rate, v.estimate
		postings[2].Amount = -(toAmount + v.amount)
	}
}

// transferSnapshot：換到的金額（toAmount）只有兌換有，沒有時不放進快照。
func transferSnapshot(e Transfer) snapshot {
	s := snapshot{
		"kind":          KindTransfer,
		"date":          e.Date,
		"item":          e.Item,
		"note":          optional(e.Note),
		"fromAccountId": e.FromAccountID,
		"toAccountId":   e.ToAccountID,
		"amount":        e.Amount,
	}
	if e.ToAmount != 0 {
		s["toAmount"] = e.ToAmount
	}
	return s
}

// finalSnapshot 是換匯成本重算後，目標交易 txID 的快照。外幣的支出和收入另外記台幣金額（homeAmount），
// 取自送出的子類別分錄，和讀到的交易的快照（StoredTransaction.snapshot）相同。
func (b built) finalSnapshot(commit Commit, txID string) snapshot {
	if b.kind == KindTransfer || b.kind == KindOpeningBalance {
		return b.snapshot
	}
	var postings []PostingRow
	for _, p := range commit.Rows.Postings {
		if p.TxID == txID {
			postings = append(postings, p)
		}
	}
	return withHomeAmount(b.snapshot, postings)
}

func expenseSnapshot(e Expense) snapshot {
	return snapshot{
		"kind":             KindExpense,
		"date":             e.Date,
		"item":             e.Item,
		"merchantId":       optional(e.MerchantID),
		"note":             optional(e.Note),
		"subcategoryId":    e.SubcategoryID,
		"paymentAccountId": e.PaymentAccountID,
		"paymentMethod":    e.PaymentMethod,
		"amount":           e.Amount,
		"currency":         e.Currency,
	}
}

// incomeSnapshot 和支出的欄位相同，付款方式是 null：支出改成收入時，付款方式記成改為 null。
func incomeSnapshot(e Income) snapshot {
	return snapshot{
		"kind":             KindIncome,
		"date":             e.Date,
		"item":             e.Item,
		"merchantId":       optional(e.MerchantID),
		"note":             optional(e.Note),
		"subcategoryId":    e.SubcategoryID,
		"paymentAccountId": e.PaymentAccountID,
		"paymentMethod":    nil,
		"amount":           e.Amount,
		"currency":         e.Currency,
	}
}
