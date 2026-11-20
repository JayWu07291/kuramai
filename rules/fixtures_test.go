package rules_test

import (
	"errors"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 測試用的付款帳戶：台幣的現金帳戶和銀行帳戶，日圓的現金帳戶和銀行帳戶，美元現金。
var (
	twdCash = rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true}
	twdBank = rules.PaymentAccount{ID: "esun", Name: "玉山", Currency: "TWD", IsCash: false}
	post    = rules.PaymentAccount{ID: "post", Name: "郵局", Currency: "TWD", IsCash: false}
	jpyCash = rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true}
	jpyBank = rules.PaymentAccount{ID: "esun-jpy", Name: "玉山日圓活存", Currency: "JPY", IsCash: false}
	usdCash = rules.PaymentAccount{ID: "cash-usd", Name: "現金（USD）", Currency: "USD", IsCash: true}
)

// posting 是一筆分錄記在哪裡、多少錢。account 和 subcategory 剛好一個不是空字串。
type posting struct {
	account, subcategory string
	amount               int64
}

// assertPostings 檢查交易 txID 送出的分錄，依順序比對。
func assertPostings(t *testing.T, commit rules.Commit, txID string, want []posting) {
	t.Helper()
	var got []posting
	var sum int64
	for _, p := range commit.Rows.Postings {
		if p.TxID != txID {
			continue
		}
		g := posting{amount: p.Amount}
		if p.PaymentAccountID != nil {
			g.account = *p.PaymentAccountID
		}
		if p.SubcategoryID != nil {
			g.subcategory = *p.SubcategoryID
		}
		got = append(got, g)
		sum += p.Amount
	}
	if sum != 0 {
		t.Errorf("分錄加總是 %d，要 0", sum)
	}
	if len(got) != len(want) {
		t.Fatalf("分錄是 %+v，要 %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("分錄是 %+v，要 %+v", got, want)
			return
		}
	}
}

func expense(date, subcategory, account string, amount int64) rules.Expense {
	return rules.Expense{
		Date: date, Item: "支出", SubcategoryID: subcategory, PaymentAccountID: account,
		Amount: amount, Currency: rules.HomeCurrency,
	}
}

// now 是測試的今天：送出的建立、修改時間和稽核紀錄的時間。
var now = time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)

// testSettings 是測試帳本的設定：上面的付款帳戶和幾個子類別。
func testSettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{twdCash, twdBank, post, jpyCash, jpyBank, usdCash},
		Subcategories: []rules.Subcategory{
			{ID: "breakfast", Kind: rules.KindExpense},
			{ID: "lunch", Kind: rules.KindExpense},
			{ID: "dinner", Kind: rules.KindExpense},
			{ID: "salary", Kind: rules.KindIncome},
			{ID: "dividend", Kind: rules.KindIncome},
		},
	}
}

// ledgerOf 是設定 s、還沒有交易的記憶體帳本：每個付款帳戶和每個幣別都放進 0 筆並標成完整。
func ledgerOf(t *testing.T, s rules.Settings) rules.Ledger {
	t.Helper()
	l := rules.NewLedger(0, s)
	var err error
	for _, c := range rules.Currencies {
		if c == rules.HomeCurrency {
			continue
		}
		if l, err = l.WithCurrency(0, c, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range s.PaymentAccounts {
		if l, err = l.WithAccount(0, a.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

// emptyLedger 是帳戶、子類別都齊全、還沒有交易的記憶體帳本。
func emptyLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return ledgerOf(t, testSettings())
}

// send 在 l 上組裝 changes（今天是 now，沒有市場匯率）並套用，回傳送出和新的記憶體帳本。
func send(t *testing.T, l rules.Ledger, changes ...rules.Change) (rules.Commit, rules.Ledger) {
	t.Helper()
	return sendInput(t, l, rules.AssembleInput{Changes: changes, Now: now, Actor: "iphone"})
}

// sendInput 在 l 上組裝 in 並套用：組裝失敗時測試失敗。新的帳本版本號是原本的加 1，和 Worker 回 200 時相同。
// in.Rates 是呼叫方取得的全部匯率：「缺少」只列出可省略的市場匯率時，回報它們取不到，再組裝 1 次（見 withUnavailable）。
func sendInput(t *testing.T, l rules.Ledger, in rules.AssembleInput) (rules.Commit, rules.Ledger) {
	t.Helper()
	c, err := assembleOptional(l, savedAt(in))
	if err != nil {
		t.Fatalf("組裝失敗：%v", err)
	}
	return c, l.Apply(c, l.Version()+1)
}

// assembleOptional 組裝 in。「缺少」列出可省略的市場匯率時，回報它們取不到，再組裝 1 次：
// 和同步套件取不到匯率時相同。其他項目（幣別、帳戶、必要的市場匯率）照樣回傳「缺少」。
func assembleOptional(l rules.Ledger, in rules.AssembleInput) (rules.Commit, error) {
	c, err := l.Assemble(in)
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		return c, err
	}
	var optional []rules.MissingItem
	for _, it := range missing.Items {
		if it.Kind == rules.MissingMarketRate && !it.Required {
			optional = append(optional, it)
		}
	}
	if len(optional) == 0 {
		return c, err
	}
	return l.Assemble(withUnavailable(in, optional))
}

// withUnavailable 是 in 加上回報取不到的市場匯率：items 中市場匯率的項目。
func withUnavailable(in rules.AssembleInput, items []rules.MissingItem) rules.AssembleInput {
	in.Rates.Unavailable = append([]rules.RateDay{}, in.Rates.Unavailable...)
	for _, it := range items {
		if it.Kind != rules.MissingMarketRate {
			continue
		}
		in.Rates.Unavailable = append(in.Rates.Unavailable, rules.RateDay{Currency: it.ID, Date: it.Date})
	}
	return in
}

// request 是在設定 s、還沒有交易的記憶體帳本上的一次組裝：只檢查設定的規則和輸入錯誤的測試用。
type request struct {
	s       rules.Settings
	changes []rules.Change
}

// assembleRequest 組裝 r，不套用。
func assembleRequest(t *testing.T, r request) (rules.Commit, error) {
	t.Helper()
	return assembleOptional(ledgerOf(t, r.s), savedAt(rules.AssembleInput{Changes: r.changes, Now: now, Actor: "iphone"}))
}

// savedAt 補上新交易的建立時間：沒寫建立時間的新交易當成在 in.Now 按下儲存。
// 同一次送出、同一天、沒寫建立時間的新交易依 id 排序；要照別的順序算的測試自己寫 CreatedAt。
func savedAt(in rules.AssembleInput) rules.AssembleInput {
	changes := make([]rules.Change, len(in.Changes))
	for i, c := range in.Changes {
		if n, ok := c.(rules.NewTransaction); ok && n.CreatedAt.IsZero() {
			n.CreatedAt = in.Now
			c = n
		}
		changes[i] = c
	}
	in.Changes = changes
	return in
}
