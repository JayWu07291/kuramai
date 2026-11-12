package rules_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 期初餘額和現金盤點的送出範例，接縫 2（api/test/cash-count.test.ts）依序送出：
//  1. commit-request-opening.json：現金的期初餘額 1,000，開帳日 2026-11-01（帳本版本號 7 → 8）。
//  2. commit-request-cash-count.json：2026-11-11 盤點現金，錢包 900，差額 100 記成未記錄的現金支出（8 → 9）。

const countExampleID = "6e2a9c47-1f3b-4d8e-a5c2-9b7d0e4f1a36"

func countExampleLedger() rules.History {
	h := exampleLedger()
	h.Subcategories = append(h.Subcategories,
		rules.Subcategory{ID: rules.UnrecordedCashID, CategoryID: "other", Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	return h
}

func openingExample() rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: rules.OpeningTxID("cash"), Entry: rules.OpeningBalance{
			Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1000,
		}}},
		History: countExampleLedger(),
		Now:     time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

// cashCountExample 的歷史是送出第 1 個範例之後讀到的：期初餘額在 11 月的交易和現金的交易中。
func cashCountExample(t *testing.T) rules.CommitInput {
	var opening rules.StoredTransaction
	if err := json.Unmarshal([]byte(`{
		"id": "opening-balance-cash", "kind": "opening_balance", "date": "2026-11-01", "item": "期初餘額", "merchant_id": null,
		"note": null, "payment_method": null, "version": 1, "created_at": "2026-11-01T09:00:00Z", "updated_at": "2026-11-01T09:00:00Z",
		"actual_amount": null,
		"postings": [
			{"payment_account_id": "cash", "subcategory_id": null, "amount": 1000, "orig_currency": null, "orig_amount": null, "fx_rate": null, "is_estimate": false}
		]
	}`), &opening); err != nil {
		t.Fatal(err)
	}
	h := countExampleLedger()
	h.MonthTransactions["2026-11"] = []rules.StoredTransaction{opening}
	h.AccountTransactions = map[string][]rules.StoredTransaction{"cash": {opening}}
	return rules.CommitInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: countExampleID, Entry: rules.CashCount{
			Date: "2026-11-11", PaymentAccountID: "cash", ActualAmount: 900,
		}}},
		History: h,
		Now:     time.Date(2026, 11, 11, 21, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

func TestAssembledOpeningMatchesOpeningRequestExample(t *testing.T) {
	assertMatchesExample(t, assemble(t, openingExample()), "commit-request-opening.json")
}

func TestAssembledCashCountMatchesCashCountRequestExample(t *testing.T) {
	assertMatchesExample(t, assemble(t, cashCountExample(t)), "commit-request-cash-count.json")
}

// 依付款帳戶讀到的交易（api-examples/account-transactions-200.json）讀得進 History.AccountTransactions，
// 讀到的期初餘額和盤點算出的帳上餘額是盤點後的實際金額 900。
func TestAccountTransactionsExampleGivesTheBookBalance(t *testing.T) {
	data, err := json.Marshal(readExample(t, "account-transactions-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	var read struct {
		Transactions []rules.StoredTransaction `json:"transactions"`
	}
	if err := json.Unmarshal(data, &read); err != nil {
		t.Fatal(err)
	}
	h := countExampleLedger()
	h.AccountTransactions = map[string][]rules.StoredTransaction{"cash": read.Transactions}
	balance, err := rules.BookBalance(h, "cash", "2026-11-30", "")
	if err != nil {
		t.Fatal(err)
	}
	if balance != 900 {
		t.Errorf("帳上餘額是 %d，要 900", balance)
	}
}
