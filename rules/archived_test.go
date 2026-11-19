package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// archivedSettings 是玉山封存，主類別其他封存，子類別晚餐封存的設定。
func archivedSettings() rules.Settings {
	s := testSettings()
	s.Categories = []rules.Category{catFood, {ID: "other", Kind: rules.KindExpense, Name: "其他", Archived: true}}
	archivedBank := twdBank
	archivedBank.Archived = true
	s.PaymentAccounts = []rules.PaymentAccount{twdCash, archivedBank}
	archivedDinner := subDinner
	archivedDinner.Archived = true
	s.Subcategories = []rules.Subcategory{subLunch, archivedDinner, subMisc}
	return s
}

func newExpense(t *testing.T, s rules.Settings, e rules.Expense) error {
	return assemble(ledgerOf(t, s), rules.NewTransaction{TxID: "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13", Entry: e})
}

func expenseOn(subcategory, account string, method rules.PaymentMethod) rules.Expense {
	return rules.Expense{Date: "2026-11-12", Item: "午餐", SubcategoryID: subcategory, PaymentAccountID: account, PaymentMethod: method, Amount: 120, Currency: "TWD"}
}

func TestNewTransactionCannotUseArchivedPaymentAccount(t *testing.T) {
	err := newExpense(t, archivedSettings(), expenseOn("lunch", "esun", rules.MethodCard))
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
}

func TestNewTransactionCannotUseArchivedSubcategory(t *testing.T) {
	err := newExpense(t, archivedSettings(), expenseOn("dinner", "cash", rules.MethodCash))
	assertInputError(t, err, rules.CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

func TestNewTransactionCannotUseSubcategoryOfArchivedCategory(t *testing.T) {
	err := newExpense(t, archivedSettings(), expenseOn("misc", "cash", rules.MethodCash))
	assertInputError(t, err, rules.CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

func TestEditedTransactionMayKeepItsArchivedSubcategoryAndPaymentAccount(t *testing.T) {
	s := archivedSettings()
	open := s
	open.PaymentAccounts = []rules.PaymentAccount{twdCash, twdBank}
	open.Subcategories = []rules.Subcategory{subLunch, subDinner, subMisc}
	dinner := rules.Expense{Date: "2026-11-10", Item: "晚餐", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 300, Currency: "TWD"}
	// 晚餐記在玉山上之後，玉山和晚餐才封存。
	_, l := send(t, ledgerOf(t, open), rules.NewTransaction{TxID: "dinner", Entry: dinner})
	archivedBank, archivedDinner := s.PaymentAccounts[1], s.Subcategories[1]
	_, l = send(t, l, rules.SavePaymentAccount{Account: archivedBank}, rules.SaveSubcategory{Subcategory: archivedDinner})
	dinner.Amount = 350
	send(t, l, rules.EditTransaction{TxID: "dinner", Entry: dinner, SeenVersion: 1})
}

func ptr[T any](v T) *T { return &v }
