package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// archivedLedger 是 11 月還沒有交易的帳本，玉山封存，主類別其他封存，子類別晚餐封存。
func archivedLedger() rules.History {
	h := ledgerHistory("2026-11")
	h.Categories = []rules.Category{catFood, {ID: "other", Kind: rules.KindExpense, Name: "其他", Archived: true}}
	archivedBank := twdBank
	archivedBank.Archived = true
	h.PaymentAccounts = []rules.PaymentAccount{twdCash, archivedBank}
	archivedDinner := subDinner
	archivedDinner.Archived = true
	h.Subcategories = []rules.Subcategory{subLunch, archivedDinner, subMisc}
	return h
}

func newExpense(h rules.History, e rules.Expense) error {
	in := settingsInput(rules.NewTransaction{TxID: "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13", Entry: e})
	in.History = h
	_, err := rules.AssembleCommit(in)
	return err
}

func expenseOn(subcategory, account string, method rules.PaymentMethod) rules.Expense {
	return rules.Expense{Date: "2026-11-12", Item: "午餐", SubcategoryID: subcategory, PaymentAccountID: account, PaymentMethod: method, Amount: 120, Currency: "TWD"}
}

func TestNewTransactionCannotUseArchivedPaymentAccount(t *testing.T) {
	err := newExpense(archivedLedger(), expenseOn("lunch", "esun", rules.MethodCard))
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
}

func TestNewTransactionCannotUseArchivedSubcategory(t *testing.T) {
	err := newExpense(archivedLedger(), expenseOn("dinner", "cash", rules.MethodCash))
	assertInputError(t, err, rules.CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

func TestNewTransactionCannotUseSubcategoryOfArchivedCategory(t *testing.T) {
	err := newExpense(archivedLedger(), expenseOn("misc", "cash", rules.MethodCash))
	assertInputError(t, err, rules.CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

func TestEditedTransactionMayKeepItsArchivedSubcategoryAndPaymentAccount(t *testing.T) {
	before := rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13", Kind: "expense", Date: "2026-11-10", Item: "晚餐", PaymentMethod: ptr(rules.MethodCard), CreatedAt: "2026-11-10T12:00:00Z", UpdatedAt: "2026-11-10T12:00:00Z", Input: rules.InputOf(rules.Expense{Date: "2026-11-10", Item: "晚餐", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 300, Currency: "TWD"})},
		Version:        1,
		Postings:       []rules.StoredPosting{{SubcategoryID: ptr("dinner"), Amount: 300}, {PaymentAccountID: ptr("esun"), Amount: -300}},
	}
	h := archivedLedger()
	h.MonthTransactions["2026-11"] = []rules.StoredTransaction{before}
	in := settingsInput(rules.EditTransaction{Before: before, Entry: rules.Expense{
		Date: "2026-11-10", Item: "晚餐", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 350, Currency: "TWD",
	}})
	in.History = h
	if _, err := rules.AssembleCommit(in); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }
