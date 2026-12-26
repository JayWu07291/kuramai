package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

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
	t.Parallel()
	err := newExpense(t, archivedSettings(), expenseOn("lunch", "esun", rules.MethodCard))
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
}

func TestNewTransactionCannotUseArchivedSubcategory(t *testing.T) {
	t.Parallel()
	err := newExpense(t, archivedSettings(), expenseOn("dinner", "cash", rules.MethodCash))
	assertInputError(t, err, rules.CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

func TestNewTransactionCannotUseSubcategoryOfArchivedCategory(t *testing.T) {
	t.Parallel()
	err := newExpense(t, archivedSettings(), expenseOn("misc", "cash", rules.MethodCash))
	assertInputError(t, err, rules.CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

func TestEditedTransactionMayKeepItsArchivedSubcategoryAndPaymentAccount(t *testing.T) {
	t.Parallel()
	s := archivedSettings()
	open := s
	open.PaymentAccounts = []rules.PaymentAccount{twdCash, twdBank}
	open.Subcategories = []rules.Subcategory{subLunch, subDinner, subMisc}
	dinner := rules.Expense{Date: "2026-11-10", Item: "晚餐", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 300, Currency: "TWD"}
	_, l := send(t, ledgerOf(t, open), rules.NewTransaction{TxID: "dinner", Entry: dinner})
	archivedBank, archivedDinner := s.PaymentAccounts[1], s.Subcategories[1]
	_, l = send(t, l, rules.SavePaymentAccount{Account: archivedBank}, rules.SaveSubcategory{Subcategory: archivedDinner})
	dinner.Amount = 350
	send(t, l, rules.EditTransaction{TxID: "dinner", Entry: dinner})
}

func TestEditedTransactionCannotMoveToAnotherArchivedSubcategoryOrPaymentAccount(t *testing.T) {
	t.Parallel()
	s := archivedSettings()
	open := s
	open.PaymentAccounts = []rules.PaymentAccount{twdCash, twdBank}
	open.Subcategories = []rules.Subcategory{subLunch, subDinner, subMisc}
	_, l := send(t, ledgerOf(t, open), rules.NewTransaction{TxID: "lunch", Entry: expenseOn("lunch", "cash", rules.MethodCash)})
	_, l = send(t, l, rules.SavePaymentAccount{Account: s.PaymentAccounts[1]}, rules.SaveSubcategory{Subcategory: s.Subcategories[1]})
	for name, c := range map[string]struct {
		entry rules.Expense
		code  rules.ErrorCode
	}{
		"封存的子類別":  {expenseOn("dinner", "cash", rules.MethodCash), rules.CodeInvalidSubcategory},
		"封存的付款帳戶": {expenseOn("lunch", "esun", rules.MethodCard), rules.CodeInvalidPaymentAccount},
	} {
		t.Run(name, func(t *testing.T) {
			assertInputError(t, assemble(l, rules.EditTransaction{TxID: "lunch", Entry: c.entry}), c.code, "")
		})
	}
}
