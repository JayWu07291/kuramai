package rules_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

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

func TestAssembledFillMatchesEstimateFillRequestExample(t *testing.T) {
	l, changes := estimateFillLedger(t)
	commit, err := l.Assemble(rules.AssembleInput{
		Changes: changes,
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Rates:   rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-11": 0.2134}}},
		Actor:   "iphone",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertMatchesExample(t, commit, "commit-request-estimate-fill.json")
}
