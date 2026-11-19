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

func estimateExample() rules.AssembleInput {
	return rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: estimateRamenID, Entry: rules.Expense{
			Date: "2026-11-11", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "esun",
			PaymentMethod: rules.MethodCard, Amount: 1800 * yen, Currency: "JPY",
		}}},
		Now:   time.Date(2026, 11, 11, 12, 30, 0, 0, time.UTC),
		Actor: "iphone",
	}
}

// estimateFillLedger 是同步套件補算前的記憶體帳本：放進「仍是估算金額的交易」的讀取範例（帳本版本號 8）。
// 回傳要補算的交易的修改。
func estimateFillLedger(t *testing.T) (rules.Ledger, []rules.Change) {
	t.Helper()
	data, err := json.Marshal(readExample(t, "estimate-transactions-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	var read struct {
		LedgerVersion int                       `json:"ledgerVersion"`
		Transactions  []rules.StoredTransaction `json:"transactions"`
	}
	if err := json.Unmarshal(data, &read); err != nil {
		t.Fatal(err)
	}
	l := rules.NewLedger(read.LedgerVersion, exampleSettings())
	if l, err = l.WithTransactions(read.LedgerVersion, read.Transactions); err != nil {
		t.Fatal(err)
	}
	changes := make([]rules.Change, len(read.Transactions))
	for i, tx := range read.Transactions {
		changes[i] = rules.FillEstimate{TxID: tx.ID}
	}
	return l, changes
}

func TestAssembledEstimateMatchesEstimateRequestExample(t *testing.T) {
	commit, _ := sendInput(t, exampleLedger(t, exampleSettings()), estimateExample())
	assertMatchesExample(t, commit, "commit-request-estimate.json")
}

// 補算的輸入是讀取範例（estimate-transactions-200.json），輸出要等於補算的送出範例。
// 記在台幣銀行帳戶上的估算只碰到台幣銀行帳戶，不用讀幣別或帳戶的完整交易。
func TestAssembledFillMatchesEstimateFillRequestExample(t *testing.T) {
	l, changes := estimateFillLedger(t)
	commit, err := l.Assemble(rules.AssembleInput{
		Changes: changes,
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Rates:   rules.Rates{Market: map[string]map[string]int64{"JPY": {"2026-11-11": 21_340_000}}},
		Actor:   "iphone",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertMatchesExample(t, commit, "commit-request-estimate-fill.json")
}
