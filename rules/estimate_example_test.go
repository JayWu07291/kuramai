package rules_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 估算金額的送出範例（api-examples/commit-request-estimate*.json），接縫 2 依序送出：
//  1. commit-request-estimate.json：用玉山刷卡付 1,800 日圓的拉麵。還沒有那一天的匯率，台幣金額先記 0（帳本版本號 7 → 8）。
//     之後「仍是估算金額的交易」的讀取（estimate-transactions-200.json）讀到這筆。
//  2. commit-request-estimate-fill.json：取得匯率 0.2134 後補算，1800 × 0.2134 = 384.12，記 384（8 → 9）。
const estimateRamenID = "9b2d5e71-3c4a-4f8e-a6b1-7d0c2e9f4a58"

func estimateExample() rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: estimateRamenID, Entry: rules.Expense{
			Date: "2026-11-11", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "esun",
			PaymentMethod: rules.MethodCard, Amount: 1800 * yen, Currency: "JPY",
		}}},
		History: exampleLedger(),
		Now:     time.Date(2026, 11, 11, 12, 30, 0, 0, time.UTC),
		Rates:   rules.Rates{Market: map[string]map[string]float64{}},
		Actor:   "iphone",
	}
}

// estimateFillExample 補算的交易是「仍是估算金額的交易」的讀取範例中的那一筆。
func estimateFillExample(t *testing.T) rules.CommitInput {
	t.Helper()
	data, err := json.Marshal(readExample(t, "estimate-transactions-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	var read struct {
		Transactions []rules.StoredTransaction `json:"transactions"`
	}
	if err := json.Unmarshal(data, &read); err != nil {
		t.Fatal(err)
	}
	changes := make([]rules.Change, len(read.Transactions))
	for i, tx := range read.Transactions {
		changes[i] = rules.FillEstimate{Before: tx}
	}
	h := exampleLedger()
	h.MonthTransactions["2026-11"] = read.Transactions
	return rules.CommitInput{
		Changes: changes,
		History: h,
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Rates:   rules.Rates{Market: map[string]map[string]float64{"JPY": {"2026-11-11": 0.2134}}},
		Actor:   "iphone",
	}
}

func TestAssembledEstimateMatchesEstimateRequestExample(t *testing.T) {
	assertMatchesExample(t, assemble(t, estimateExample()), "commit-request-estimate.json")
}

// 補算的輸入是讀取範例（estimate-transactions-200.json），輸出要等於補算的送出範例。
func TestAssembledFillMatchesEstimateFillRequestExample(t *testing.T) {
	assertMatchesExample(t, assemble(t, estimateFillExample(t)), "commit-request-estimate-fill.json")
}
