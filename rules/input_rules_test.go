package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 每種交易種類的不合法輸入：AssembleCommit 回傳 InputError，不組出送出的內容。
// 從 worker/test 的 transactions、income、transfers、payment、resolve-fields 移植。

func newEntry(entry rules.Entry) rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13", Entry: entry}},
		History: ledgerHistory("2026-11"),
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

func lunch() rules.Expense {
	return rules.Expense{Date: "2026-11-12", Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 120, Currency: "TWD"}
}

func salary() rules.Income {
	return rules.Income{Date: "2026-11-05", Item: "薪資", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 30000, Currency: "TWD"}
}

func withdraw() rules.Transfer {
	return rules.Transfer{Date: "2026-11-08", Item: "ATM 提款", FromAccountID: "esun", ToAccountID: "cash", Amount: 3000}
}

func TestValidEntriesOfEveryKindAreAccepted(t *testing.T) {
	for name, entry := range map[string]rules.Entry{"支出": lunch(), "收入": salary(), "轉帳": withdraw()} {
		t.Run(name, func(t *testing.T) {
			if _, err := rules.AssembleCommit(newEntry(entry)); err != nil {
				t.Errorf("合法的%s要通過，收到 %v", name, err)
			}
		})
	}
}

func TestInvalidEntriesAreRejected(t *testing.T) {
	expense := func(edit func(*rules.Expense)) rules.Entry { e := lunch(); edit(&e); return e }
	income := func(edit func(*rules.Income)) rules.Entry { e := salary(); edit(&e); return e }
	transfer := func(edit func(*rules.Transfer)) rules.Entry { e := withdraw(); edit(&e); return e }
	cases := []struct {
		name  string
		entry rules.Entry
		code  rules.ErrorCode
	}{
		{"支出金額是 0", expense(func(e *rules.Expense) { e.Amount = 0 }), rules.CodeInvalidAmount},
		{"支出金額是負的", expense(func(e *rules.Expense) { e.Amount = -1 }), rules.CodeInvalidAmount},
		{"支出的交易日不是 YYYY-MM-DD", expense(func(e *rules.Expense) { e.Date = "2026/11/12" }), rules.CodeInvalidDate},
		{"支出的交易日不存在", expense(func(e *rules.Expense) { e.Date = "2026-02-30" }), rules.CodeInvalidDate},
		{"支出記在收入子類別上", expense(func(e *rules.Expense) { e.SubcategoryID = "salary" }), rules.CodeInvalidSubcategory},
		{"支出記在不存在的子類別上", expense(func(e *rules.Expense) { e.SubcategoryID = "no-such" }), rules.CodeInvalidSubcategory},
		{"支出的付款帳戶不存在", expense(func(e *rules.Expense) { e.PaymentAccountID = "no-such" }), rules.CodeInvalidPaymentAccount},
		{"現金帳戶刷卡", expense(func(e *rules.Expense) { e.PaymentMethod = rules.MethodCard }), rules.CodeInvalidPaymentMethod},
		{"銀行帳戶用現金付", expense(func(e *rules.Expense) { e.PaymentAccountID = "esun" }), rules.CodeInvalidPaymentMethod},
		{"台幣現金帳戶付日圓", expense(func(e *rules.Expense) { e.Currency = "JPY" }), rules.CodeForeignCurrencyNotAllowed},
		{"收入金額是 0", income(func(e *rules.Income) { e.Amount = 0 }), rules.CodeInvalidAmount},
		{"收入金額是負的", income(func(e *rules.Income) { e.Amount = -1 }), rules.CodeInvalidAmount},
		{"收入的交易日不存在", income(func(e *rules.Income) { e.Date = "2026-13-01" }), rules.CodeInvalidDate},
		{"收入記在支出子類別上", income(func(e *rules.Income) { e.SubcategoryID = "lunch" }), rules.CodeInvalidSubcategory},
		{"收入的存入帳戶不存在", income(func(e *rules.Income) { e.PaymentAccountID = "no-such" }), rules.CodeInvalidPaymentAccount},
		{"日圓帳戶收台幣", income(func(e *rules.Income) { e.PaymentAccountID = "esun-jpy" }), rules.CodeCurrencyLocked},
		{"轉帳金額是 0", transfer(func(e *rules.Transfer) { e.Amount = 0 }), rules.CodeInvalidAmount},
		{"轉帳金額是負的", transfer(func(e *rules.Transfer) { e.Amount = -1 }), rules.CodeInvalidAmount},
		{"轉帳的交易日不存在", transfer(func(e *rules.Transfer) { e.Date = "2026-11-31" }), rules.CodeInvalidDate},
		{"轉出和轉入是同一個帳戶", transfer(func(e *rules.Transfer) { e.ToAccountID = "esun" }), rules.CodeSameAccount},
		{"轉出和轉入是同一個不存在的帳戶", transfer(func(e *rules.Transfer) { e.FromAccountID, e.ToAccountID = "x", "x" }), rules.CodeSameAccount},
		{"轉出不是付款帳戶", transfer(func(e *rules.Transfer) { e.FromAccountID = "lunch" }), rules.CodeInvalidPaymentAccount},
		{"轉入不是付款帳戶", transfer(func(e *rules.Transfer) { e.ToAccountID = "salary" }), rules.CodeInvalidPaymentAccount},
		{"不同外幣之間轉帳", transfer(func(e *rules.Transfer) { e.FromAccountID, e.ToAccountID = "cash-jpy", "cash-usd" }), rules.CodeCurrencyMismatch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := rules.AssembleCommit(newEntry(c.entry))
			assertInputError(t, err, c.code, "")
		})
	}
}

// 規則允許、但計算還沒移植的外幣交易：估算金額、電子支付照實記、換匯成本、兌換（#162、#163）。
func TestForeignEntriesAreNotSupportedYet(t *testing.T) {
	cases := map[string]rules.Entry{
		"台幣銀行刷卡付日圓（估算）":  rules.Expense{Date: "2026-11-12", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 1000, Currency: "JPY"},
		"日圓現金付日圓（換匯成本）":  rules.Expense{Date: "2026-11-12", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", PaymentMethod: rules.MethodCash, Amount: 1000, Currency: "JPY"},
		"外幣收入存進台幣銀行（估算）": rules.Income{Date: "2026-11-12", Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500, Currency: "JPY"},
		"日圓帳戶之間的轉帳":      rules.Transfer{Date: "2026-11-12", Item: "存錢", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 1000},
		"台幣換日圓（兌換）":      rules.Transfer{Date: "2026-11-12", Item: "換匯", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 3000},
	}
	for name, entry := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := rules.AssembleCommit(newEntry(entry))
			assertInputError(t, err, rules.CodeNotSupportedYet, "")
		})
	}
}

// payment.test.ts「沒帶付款方式時，用帳戶允許的第一個：現金帳戶是現金，銀行帳戶是刷卡」。
func TestExpenseWithoutPaymentMethodUsesTheAccountsFirstAllowedMethod(t *testing.T) {
	for account, want := range map[string]rules.PaymentMethod{"cash": rules.MethodCash, "esun": rules.MethodCard} {
		t.Run(account, func(t *testing.T) {
			e := lunch()
			e.PaymentAccountID, e.PaymentMethod = account, ""
			commit, err := rules.AssembleCommit(newEntry(e))
			if err != nil {
				t.Fatal(err)
			}
			if got := commit.Rows.Transactions[0].PaymentMethod; got == nil || *got != want {
				t.Errorf("付款方式是 %v，要 %s", got, want)
			}
			if got := auditOf(t, commit, "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13")["paymentMethod"][1]; got != `"`+string(want)+`"` {
				t.Errorf("稽核紀錄的付款方式是 %s，要 %s", got, want)
			}
		})
	}
}

// 品項和備註去掉前後空白；備註只有空白時是沒填（validation.ts 的 item、note）。
func TestItemAndNoteAreTrimmed(t *testing.T) {
	e := lunch()
	e.Item, e.Note = "  午餐 ", "   "
	commit, err := rules.AssembleCommit(newEntry(e))
	if err != nil {
		t.Fatal(err)
	}
	if got := commit.Rows.Transactions[0]; got.Item != "午餐" || got.Note != nil {
		t.Errorf("品項是 %q、備註是 %v，要「午餐」和沒填", got.Item, got.Note)
	}
}

// transfers.test.ts「轉帳不能改成支出，支出也不能改成轉帳」。
func TestTransferAndCategorizedKindsCannotBeEditedIntoEachOther(t *testing.T) {
	cases := []struct {
		name   string
		before rules.StoredTransaction
		entry  rules.Entry
	}{
		{"轉帳改成支出", storedWithdraw(), rules.Expense{Date: "2026-11-08", Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 3000, Currency: "TWD"}},
		{"轉帳改成收入", storedWithdraw(), salary()},
		{"支出改成轉帳", storedLunch(t), withdraw()},
		{"收入改成轉帳", storedSalary(), withdraw()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := ledgerHistory("2026-11")
			_, err := rules.AssembleCommit(rules.CommitInput{
				Changes: []rules.Change{rules.EditTransaction{Before: c.before, Entry: c.entry}},
				History: h,
				Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
				Actor:   "iphone",
			})
			assertInputError(t, err, rules.CodeKindChanged, "轉帳不能改成支出或收入，支出和收入也不能改成轉帳")
		})
	}
}

// resolveFields 先擋下種類互改，再檢查其他欄位：轉帳改成記錯子類別的支出時，原因是種類互改。
func TestKindChangeIsReportedBeforeOtherProblems(t *testing.T) {
	e := lunch()
	e.SubcategoryID = "no-such"
	_, err := rules.AssembleCommit(rules.CommitInput{
		Changes: []rules.Change{rules.EditTransaction{Before: storedWithdraw(), Entry: e}},
		History: ledgerHistory("2026-11"),
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	})
	assertInputError(t, err, rules.CodeKindChanged, "")
}
