package rules_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const countExampleID = "6e2a9c47-1f3b-4d8e-a5c2-9b7d0e4f1a36"

func countExampleSettings() rules.Settings {
	s := exampleSettings()
	s.Subcategories = append(s.Subcategories,
		rules.Subcategory{ID: rules.UnrecordedCashID, CategoryID: "other", Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	return s
}

func openingExample() rules.AssembleInput {
	return rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: rules.OpeningTxID("cash"), Entry: rules.OpeningBalance{
			Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1000 * twd,
		}}},
		Now:   time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
		Actor: "iphone",
	}
}

func cashCountExample() rules.AssembleInput {
	return rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: countExampleID, Entry: rules.CashCount{
			Date: "2026-11-11", PaymentAccountID: "cash", ActualAmount: 900 * twd,
		}}},
		Now:   time.Date(2026, 11, 11, 21, 0, 0, 0, time.UTC),
		Actor: "iphone",
	}
}

func TestAssembledOpeningMatchesOpeningRequestExample(t *testing.T) {
	commit, _ := sendInput(t, exampleLedger(t, countExampleSettings()), openingExample())
	assertMatchesExample(t, commit, "commit-request-opening.json")
}

func TestAssembledCashCountMatchesCashCountRequestExample(t *testing.T) {
	_, l := sendInput(t, exampleLedger(t, countExampleSettings()), openingExample())
	commit, _ := sendInput(t, l, cashCountExample())
	assertMatchesExample(t, commit, "commit-request-cash-count.json")
}

const countCascadeLunchID = "b4e81f2c-7a93-4d5e-8c16-0f2a9d3e7b58"

func cashCountCascadeExample() rules.AssembleInput {
	return rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: countCascadeLunchID, Entry: rules.Expense{
			Date: "2026-11-05", Item: "便當", SubcategoryID: "lunch", PaymentAccountID: "cash",
			PaymentMethod: rules.MethodCash, Amount: 100 * twd, Currency: rules.HomeCurrency,
		}}},
		Now:   time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor: "iphone",
	}
}

func TestAssembledCashCountCascadeMatchesCashCountCascadeRequestExample(t *testing.T) {
	_, l := sendInput(t, exampleLedger(t, countExampleSettings()), openingExample())
	_, l = sendInput(t, l, cashCountExample())
	commit, _ := sendInput(t, l, cashCountCascadeExample())
	assertMatchesExample(t, commit, "commit-request-cash-count-cascade.json")
}

func TestAccountTransactionsExampleGivesTheBookBalance(t *testing.T) {
	data, err := json.Marshal(readExample(t, "account-transactions-200.json"))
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
	l, err := rules.NewLedger(read.LedgerVersion, countExampleSettings()).WithAccount(read.LedgerVersion, "cash", read.Transactions)
	if err != nil {
		t.Fatal(err)
	}
	balance, err := l.BookBalance("cash", "2026-11-30", "")
	if err != nil {
		t.Fatal(err)
	}
	if balance != 900*twd {
		t.Errorf("帳上餘額是 %d，要 900000", balance)
	}
}
