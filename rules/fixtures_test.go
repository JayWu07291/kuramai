package rules_test

import (
	"testing"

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

// ledgerHistory 是帳戶、子類別都齊全，給定的月份都還沒有交易的帳本。
func ledgerHistory(months ...string) rules.History {
	h := rules.History{
		MonthTransactions: map[string][]rules.StoredTransaction{},
		PaymentAccounts:   []rules.PaymentAccount{twdCash, twdBank, post, jpyCash, jpyBank, usdCash},
		Subcategories: []rules.Subcategory{
			{ID: "breakfast", Kind: rules.KindExpense},
			{ID: "lunch", Kind: rules.KindExpense},
			{ID: "dinner", Kind: rules.KindExpense},
			{ID: "salary", Kind: rules.KindIncome},
			{ID: "dividend", Kind: rules.KindIncome},
		},
	}
	for _, m := range months {
		h.MonthTransactions[m] = []rules.StoredTransaction{}
	}
	return h
}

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

// storedExpense 是讀到的一筆台幣支出：子類別 +amount、付款帳戶 −amount。
func storedExpense(id, date, subcategory, account string, amount int64) rules.StoredTransaction {
	method := rules.MethodCash
	return rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: id, Kind: "expense", Date: date, Item: "支出", PaymentMethod: &method, CreatedAt: "2026-10-01T00:00:00Z", UpdatedAt: "2026-10-01T00:00:00Z", Input: rules.InputOf(rules.Expense{Date: date, Item: "支出", SubcategoryID: subcategory, PaymentAccountID: account, PaymentMethod: method, Amount: amount, Currency: rules.HomeCurrency})},
		Version:        1,
		Postings: []rules.StoredPosting{
			{SubcategoryID: &subcategory, Amount: amount},
			{PaymentAccountID: &account, Amount: -amount},
		},
	}
}

func expense(date, subcategory, account string, amount int64) rules.Expense {
	return rules.Expense{
		Date: date, Item: "支出", SubcategoryID: subcategory, PaymentAccountID: account,
		Amount: amount, Currency: rules.HomeCurrency,
	}
}
