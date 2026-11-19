package rules_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 外幣的送出範例（api-examples/commit-request-fx*.json），接縫 2 依序送出：
//  1. commit-request-fx.json：新增付款帳戶現金（JPY），用它付 1,000 日圓的拉麵。還沒有換匯成本，依市場匯率 0.2134 估算成 213。
//  2. commit-request-fx-cascade.json：補記一筆更早的兌換，玉山 14,500 台幣換 50,000 日圓。拉麵成為連帶交易，改依換匯成本 0.29 算成 290。
const (
	fxRamenID    = "3c7e9a51-8d2f-4b6a-9e1c-5f0a2d4b8c63"
	fxExchangeID = "7f1b4d92-6a3e-4c8f-b5d0-2e9a8c1f6b47"
)

// exampleLedger 是接縫 2 的 resetLedger 之後的帳本：付款帳戶現金、玉山，預設子類別中這兩個範例用到的午餐和匯兌損益。
func exampleLedger() rules.History {
	return rules.History{
		MonthTransactions: map[string][]rules.StoredTransaction{"2026-11": {}},
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, Icon: "wallet", SortOrder: 1},
			{ID: "esun", Name: "玉山", Currency: "TWD", Icon: "landmark", SortOrder: 2},
		},
		Categories: []rules.Category{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食"},
			{ID: "other", Kind: rules.KindExpense, Name: "其他"},
		},
		Subcategories: []rules.Subcategory{
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐"},
			{ID: rules.FxGainLossID, CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true},
		},
		FxTransactions: map[string][]rules.StoredTransaction{"JPY": {}},
	}
}

var jpyCashExample = rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true, Icon: "wallet", SortOrder: 3}

func fxExample() rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{
			rules.SavePaymentAccount{Account: jpyCashExample},
			rules.NewTransaction{TxID: fxRamenID, Entry: rules.Expense{
				Date: "2026-11-11", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy",
				PaymentMethod: rules.MethodCash, Amount: 1000 * yen, Currency: "JPY",
			}},
		},
		History: exampleLedger(),
		Now:     time.Date(2026, 11, 11, 12, 30, 0, 0, time.UTC),
		Rates:   rules.Rates{Market: map[string]map[string]float64{"JPY": {"2026-11-11": 0.2134}}},
		Actor:   "iphone",
	}
}

// fxCascadeExample 的歷史是送出第 1 個範例之後讀到的：拉麵在 11 月的交易和日圓的外幣交易中。
func fxCascadeExample(t *testing.T) rules.CommitInput {
	var ramen rules.StoredTransaction
	if err := json.Unmarshal([]byte(`{
		"id": "`+fxRamenID+`", "kind": "expense", "date": "2026-11-11", "item": "拉麵", "merchant_id": null, "note": null,
		"payment_method": "cash", "version": 1, "created_at": "2026-11-11T12:30:00Z", "updated_at": "2026-11-11T12:30:00Z",
		"input": {"kind": "expense", "date": "2026-11-11", "item": "拉麵", "merchantId": "", "note": "", "subcategoryId": "lunch",
			"paymentAccountId": "cash-jpy", "paymentMethod": "cash", "amount": 100000, "currency": "JPY", "homeAmount": 0},
		"pending_fill": false,
		"postings": [
			{"payment_account_id": null, "subcategory_id": "lunch", "amount": 213, "orig_currency": "JPY", "orig_amount": 100000, "fx_rate": 0.2134, "is_estimate": true},
			{"payment_account_id": "cash-jpy", "subcategory_id": null, "amount": -213, "orig_currency": "JPY", "orig_amount": -100000, "fx_rate": 0.2134, "is_estimate": true}
		]
	}`), &ramen); err != nil {
		t.Fatal(err)
	}
	h := exampleLedger()
	h.PaymentAccounts = append(h.PaymentAccounts, jpyCashExample)
	h.MonthTransactions["2026-11"] = []rules.StoredTransaction{ramen}
	h.FxTransactions["JPY"] = []rules.StoredTransaction{ramen}
	return rules.CommitInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: fxExchangeID, Entry: rules.Transfer{
			Date: "2026-11-10", Item: "換日圓", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 14500, ToAmount: 50000 * yen,
		}}},
		History: h,
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

func assertMatchesExample(t *testing.T, commit rules.Commit, name string) {
	t.Helper()
	want := readExample(t, name)
	delete(want, "commitId")
	delete(want, "ledgerVersion")
	if got := asJSON(t, commit); !reflect.DeepEqual(got, want) {
		data, _ := json.MarshalIndent(commit, "", "  ")
		t.Errorf("送出的內容和 %s 不同，收到：\n%s", name, data)
	}
}

func TestAssembledForeignExpenseMatchesFxRequestExample(t *testing.T) {
	assertMatchesExample(t, assemble(t, fxExample()), "commit-request-fx.json")
}

func TestAssembledCascadeMatchesFxCascadeRequestExample(t *testing.T) {
	assertMatchesExample(t, assemble(t, fxCascadeExample(t)), "commit-request-fx-cascade.json")
}
