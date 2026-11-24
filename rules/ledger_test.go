package rules_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestBookBalanceAfterApplyingCountsTheSentExpense(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	got, err := l.BookBalance("cash", "2026-11-11", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != -180 {
		t.Errorf("帳上餘額是 %d，要 -180", got)
	}
}

func assertMissing(t *testing.T, err error, want ...rules.MissingItem) {
	t.Helper()
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		t.Fatalf("錯誤是 %v，要 *MissingError", err)
	}
	if !reflect.DeepEqual(missing.Items, want) {
		t.Errorf("缺少 %+v，要 %+v", missing.Items, want)
	}
}

func assemble(l rules.Ledger, changes ...rules.Change) error {
	_, err := assembleOptional(l, savedAt(rules.AssembleInput{Changes: changes, Now: now, Actor: "iphone"}))
	return err
}

func TestAssembleListsEveryTargetTransactionMissingFromTheLedger(t *testing.T) {
	err := assemble(emptyLedger(t),
		rules.EditTransaction{TxID: "a", Entry: expense("2026-11-11", "lunch", "esun", 100), SeenVersion: 1},
		rules.DeleteTransaction{TxID: "b", SeenVersion: 1},
		rules.FillEstimate{TxID: "c"},
	)
	assertMissing(t, err,
		rules.MissingItem{Kind: rules.MissingTransaction, ID: "a"},
		rules.MissingItem{Kind: rules.MissingTransaction, ID: "b"},
		rules.MissingItem{Kind: rules.MissingTransaction, ID: "c"},
	)
}

func partialLedger(t *testing.T, except ...string) rules.Ledger {
	t.Helper()
	skip := map[string]bool{}
	for _, e := range except {
		skip[e] = true
	}
	l := rules.NewLedger(0, testSettings())
	var err error
	for _, c := range rules.Currencies {
		if c != rules.HomeCurrency && !skip[c] {
			if l, err = l.WithCurrency(0, c, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, a := range testSettings().PaymentAccounts {
		if !skip[a.ID] {
			if l, err = l.WithAccount(0, a.ID, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	return l
}

func TestAssembleReportsAMissingCurrencyForAForeignAccountPayment(t *testing.T) {
	err := assemble(partialLedger(t, "JPY"), rules.NewTransaction{TxID: "ramen", Entry: rules.Expense{
		Date: "2026-11-11", SubcategoryID: "lunch", PaymentAccountID: jpyBank.ID, Amount: 120000, Currency: "JPY",
	}})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingCurrency, ID: "JPY"})
}

func TestAssembleReportsAMissingAccountForACashAccountPayment(t *testing.T) {
	err := assemble(partialLedger(t, "cash"), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingAccount, ID: "cash"})
}

func TestAssembleListsTheCurrencyAndTheAccountInTheSameRound(t *testing.T) {
	err := assemble(partialLedger(t, "JPY", jpyCash.ID), rules.NewTransaction{TxID: "ramen", Entry: rules.Expense{
		Date: "2026-11-11", SubcategoryID: "lunch", PaymentAccountID: jpyCash.ID, Amount: 120000, Currency: "JPY",
	}})
	assertMissing(t, err,
		rules.MissingItem{Kind: rules.MissingCurrency, ID: "JPY"},
		rules.MissingItem{Kind: rules.MissingAccount, ID: jpyCash.ID},
	)
}

func TestAssembleReportsTheAccountTheEditedTransactionLeaves(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	stored, _ := l.Transaction("lunch")
	partial, err := partialLedger(t, "cash").WithTransactions(0, []rules.StoredTransaction{stored})
	if err != nil {
		t.Fatal(err)
	}
	err = assemble(partial, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "esun", 180), SeenVersion: 1})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingAccount, ID: "cash"})
}

func TestBookBalanceOfAnAccountMissingFromTheLedgerIsAMissingError(t *testing.T) {
	_, err := partialLedger(t, "cash").BookBalance("cash", "2026-11-11", "")
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingAccount, ID: "cash"})
}

func TestFxCostOfACurrencyMissingFromTheLedgerIsAMissingError(t *testing.T) {
	_, err := partialLedger(t, "JPY").FxCost("JPY", "2026-11-11")
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingCurrency, ID: "JPY"})
}

func TestFxCostIsThePoolOfTheCurrencyAtTheEndOfTheDay(t *testing.T) {
	_, l := send(t, emptyLedger(t),
		rules.NewTransaction{TxID: "in", Entry: rules.Transfer{Date: "2026-11-01", FromAccountID: "esun", ToAccountID: jpyBank.ID, Amount: 2200, ToAmount: 1000000}},
		rules.NewTransaction{TxID: "pay", Entry: rules.Expense{Date: "2026-11-02", SubcategoryID: "lunch", PaymentAccountID: jpyBank.ID, Amount: 250000, Currency: "JPY"}},
	)
	for date, want := range map[string]rules.FxPool{
		"2026-10-31": {},
		"2026-11-01": {Balance: 1000000, Cost: 2200},
		"2026-11-02": {Balance: 750000, Cost: 1650},
	} {
		got, err := l.FxCost("JPY", date)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s 的池是 %+v，要 %+v", date, got, want)
		}
	}
}

func TestAssembleReportsAConflictWhenTheTargetVersionChanged(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	_, l = send(t, l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 200), SeenVersion: 1})
	err := assemble(l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 150), SeenVersion: 1})
	var conflict *rules.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("錯誤是 %v，要 *ConflictError", err)
	}
	if conflict.TxID != "lunch" || conflict.Seen != 1 || conflict.Current != 2 {
		t.Errorf("衝突是 %+v", *conflict)
	}
}

func TestAConflictCarriesTheTargetAsTheLedgerHasIt(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	_, l = send(t, l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 200), SeenVersion: 1})
	err := assemble(l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 150), SeenVersion: 1})
	var conflict *rules.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("錯誤是 %v，要 *ConflictError", err)
	}
	want, _ := l.Transaction("lunch")
	if conflict.Theirs.Version != 2 || string(conflict.Theirs.Input) != string(want.Input) {
		t.Errorf("別台的版本是 %+v，要 %+v", conflict.Theirs, want)
	}
}

func TestAssembleReportsATargetDeletedOnAnotherDeviceAsAConflictNotAsMissing(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	_, l = send(t, l, rules.DeleteTransaction{TxID: "lunch", SeenVersion: 1})
	err := assemble(l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 150), SeenVersion: 1})
	var conflict *rules.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("錯誤是 %v，要 *ConflictError", err)
	}
	var missing *rules.MissingError
	if errors.As(err, &missing) {
		t.Error("已被別台刪除的交易不是缺少")
	}
}

func TestPuttingAReadFromAnotherLedgerVersionIsALedgerVersionError(t *testing.T) {
	_, err := rules.NewLedger(7, testSettings()).WithCurrency(8, "JPY", nil)
	var mismatch *rules.LedgerVersionError
	if !errors.As(err, &mismatch) {
		t.Fatalf("錯誤是 %v，要 *LedgerVersionError", err)
	}
	if *mismatch != (rules.LedgerVersionError{Ledger: 7, Read: 8}) {
		t.Errorf("錯誤是 %+v", *mismatch)
	}
}

func TestAssembleRejectsTheSameTransactionTwiceInOneCommit(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	err := assemble(l,
		rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 200), SeenVersion: 1},
		rules.DeleteTransaction{TxID: "lunch", SeenVersion: 1},
	)
	var dup *rules.DuplicateError
	if !errors.As(err, &dup) || dup.TxID != "lunch" {
		t.Fatalf("錯誤是 %v，要交易 lunch 的 *DuplicateError", err)
	}
}

func TestApplyingACommitLetsTheNextEditAssembleWithoutReadingAgain(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	_, l = send(t, l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 200), SeenVersion: 1})
	if balance, _ := l.BookBalance("cash", "2026-11-11", ""); balance != -200 {
		t.Errorf("帳上餘額是 %d，要 -200", balance)
	}
}

func TestApplyingAnEditRaisesTheTargetVersionByOne(t *testing.T) {
	_, l := send(t, emptyLedger(t), rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180)})
	_, l = send(t, l, rules.EditTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 200), SeenVersion: 1})
	if got, _ := l.Transaction("lunch"); got.Version != 2 {
		t.Errorf("修改後的版本是 %d，要 2", got.Version)
	}
}

func TestApplyTakesTheLedgerVersionOfThe200Response(t *testing.T) {
	l := emptyLedger(t)
	c, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: "lunch", Entry: expense("2026-11-11", "lunch", "cash", 180), CreatedAt: now}}, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Apply(c, 42).Version(); got != 42 {
		t.Errorf("帳本版本號是 %d，要 42", got)
	}
}

func TestApplyKeepsTheVersionOfACascadedTransaction(t *testing.T) {
	_, l := send(t, emptyLedger(t),
		rules.NewTransaction{TxID: "pay", Entry: rules.Expense{Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: jpyBank.ID, Amount: 100000, Currency: "JPY"}},
	)
	c, l := send(t, l, rules.NewTransaction{TxID: "in", Entry: rules.Transfer{Date: "2026-11-01", FromAccountID: "esun", ToAccountID: jpyBank.ID, Amount: 2200, ToAmount: 1000000}})
	if len(c.Targets) != 1 {
		t.Fatalf("targets 是 %+v，要只有兌換", c.Targets)
	}
	pay, _ := l.Transaction("pay")
	if pay.Version != 1 || pay.Postings[0].Amount != 220 {
		t.Errorf("付款的版本是 %d、台幣金額 %d，要 1 和 220", pay.Version, pay.Postings[0].Amount)
	}
}

func TestALaterChangeInTheSameCommitSeesTheSettingsOfAnEarlierOne(t *testing.T) {
	wallet := rules.PaymentAccount{ID: "wallet", Name: "零錢包", Currency: "TWD", IsCash: true}
	l := emptyLedger(t)
	l, err := l.WithAccount(0, wallet.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, l = send(t, l,
		rules.SavePaymentAccount{Account: wallet},
		rules.NewTransaction{TxID: "snack", Entry: expense("2026-11-11", "breakfast", wallet.ID, 60)},
	)
	if balance, _ := l.BookBalance(wallet.ID, "2026-11-11", ""); balance != -60 {
		t.Errorf("零錢包的帳上餘額是 %d，要 -60", balance)
	}
	archived := rules.Subcategory{ID: "dinner", Kind: rules.KindExpense, Name: "晚餐", CategoryID: "food", Archived: true}
	l2 := ledgerOf(t, rules.Settings{
		PaymentAccounts: testSettings().PaymentAccounts,
		Categories:      []rules.Category{{ID: "food", Kind: rules.KindExpense, Name: "飲食"}},
		Subcategories:   []rules.Subcategory{{ID: "dinner", Kind: rules.KindExpense, Name: "晚餐", CategoryID: "food"}},
	})
	err = assemble(l2, rules.SaveSubcategory{Subcategory: archived}, rules.NewTransaction{TxID: "late", Entry: expense("2026-11-11", "dinner", "cash", 300)})
	assertInputError(t, err, rules.CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

func TestTransactionsReadByIDFeedTheLedger(t *testing.T) {
	data, err := json.Marshal(readExample(t, "transactions-by-id-200.json"))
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
	l, err := rules.NewLedger(read.LedgerVersion, testSettings()).WithTransactions(read.LedgerVersion, read.Transactions)
	if err != nil {
		t.Fatal(err)
	}
	var conflict *rules.ConflictError
	if err := assemble(l, rules.DeleteTransaction{TxID: lunchID, SeenVersion: 1}); !errors.As(err, &conflict) {
		t.Errorf("刪除已被別台刪除的午餐，錯誤是 %v，要 *ConflictError", err)
	}
	err = assemble(l, rules.EditTransaction{TxID: read.Transactions[0].ID, Entry: expense("2026-11-11", "dinner", "cash", 250), SeenVersion: 1})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingAccount, ID: "cash"})
}
