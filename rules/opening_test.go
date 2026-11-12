package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 期初餘額（GLOSSARY「期初餘額」），移植自舊的 payment-accounts.ts、foreign-cash.test.ts、ledger-invariants.test.ts。
// 新帳本沒有 equity：期初餘額只有付款帳戶 1 筆分錄（#164）。

func openingOf(account, date string, amount, orig int64) rules.NewTransaction {
	return rules.NewTransaction{TxID: rules.OpeningTxID(account), Entry: rules.OpeningBalance{Date: date, PaymentAccountID: account, Amount: amount, OrigAmount: orig}}
}

// openingLedger 是 10 月和 11 月都讀到了、還沒有交易的帳本。
func openingLedger() rules.History {
	return ledgerHistory("2026-10", "2026-11")
}

func TestOpeningBalanceIsOnePostingOnThePaymentAccount(t *testing.T) {
	commit := assemble(t, countInput(openingLedger(), openingOf(twdCash.ID, "2026-10-01", 5000, 0)))
	if len(commit.Rows.Postings) != 1 {
		t.Fatalf("期初餘額只有 1 筆分錄，收到 %+v", commit.Rows.Postings)
	}
	p := commit.Rows.Postings[0]
	if p.PaymentAccountID == nil || *p.PaymentAccountID != twdCash.ID || p.SubcategoryID != nil || p.Amount != 5000 || p.OrigAmount != nil {
		t.Errorf("分錄是 %+v，要現金 +5000", p)
	}
	row := commit.Rows.Transactions[0]
	if row.ID != "opening-balance-cash" || row.Kind != "opening_balance" || row.Item != "期初餘額" || row.Date != "2026-10-01" {
		t.Errorf("交易列是 %+v", row)
	}
}

// 期初餘額計入開帳日月份的帳戶那一格；不碰子類別，月支出和月收入不受影響。
func TestOpeningBalanceIsInTheMonthlySummaryOfTheOpeningMonth(t *testing.T) {
	commit := assemble(t, countInput(openingLedger(), openingOf(twdCash.ID, "2026-10-01", 5000, 0)))
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-10", account: twdCash.ID}: 5000,
	})
}

// 期初餘額可以是 0 或負數（例如信用卡的帳戶）。
func TestOpeningBalanceCanBeNegative(t *testing.T) {
	commit := assemble(t, countInput(openingLedger(), openingOf(twdBank.ID, "2026-10-01", -1200, 0)))
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-10", account: twdBank.ID}: -1200,
	})
}

// 再設定一次是修改同一筆：月彙總是新的值，稽核紀錄記金額和開帳日的變化。
func TestSettingTheOpeningBalanceAgainEditsTheSameTransaction(t *testing.T) {
	before := storedOpening(twdCash.ID, "2026-10-01", 5000)
	h := openingLedger()
	h.MonthTransactions["2026-10"] = []rules.StoredTransaction{before}
	commit := assemble(t, countInput(h, rules.EditTransaction{Before: before, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: twdCash.ID, Amount: 4321}}))
	if *commit.Targets[0].Version != 1 || commit.Targets[0].TxID != before.ID {
		t.Errorf("目標交易是 %+v，要讀取時的期初餘額", commit.Targets[0])
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-10", account: twdCash.ID}: 0,
		{month: "2026-11", account: twdCash.ID}: 4321,
	})
	assertAudit(t, auditOf(t, commit, before.ID), map[string][2]string{
		"amount": {"5000", "4321"},
		"date":   {`"2026-10-01"`, `"2026-11-01"`},
	})
}

func TestOpeningBalanceInputRules(t *testing.T) {
	cases := []struct {
		name    string
		opening rules.NewTransaction
		code    rules.ErrorCode
	}{
		{"台幣帳戶不能給原幣金額", openingOf(twdCash.ID, "2026-10-01", 2900, 1), rules.CodeInvalidAmount},
		{"外幣帳戶有台幣成本卻沒給原幣金額", openingOf(jpyCash.ID, "2026-10-01", 2900, 0), rules.CodeInvalidAmount},
		{"外幣帳戶的原幣金額是負的", openingOf(jpyCash.ID, "2026-10-01", 2900, -1), rules.CodeInvalidAmount},
		{"找不到帳戶", openingOf("no-such", "2026-10-01", 100, 0), rules.CodeInvalidPaymentAccount},
		{"開帳日不存在", openingOf(twdCash.ID, "2026-10-32", 100, 0), rules.CodeInvalidDate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := rules.AssembleCommit(countInput(openingLedger(), c.opening))
			assertInputError(t, err, c.code, "")
		})
	}
}

// 和舊 TS 相同：封存的付款帳戶也可以設期初餘額。
func TestArchivedAccountCanHaveAnOpeningBalance(t *testing.T) {
	h := openingLedger()
	h.PaymentAccounts[0].Archived = true
	assemble(t, countInput(h, openingOf(twdCash.ID, "2026-10-01", 5000, 0)))
}

// 一個付款帳戶一筆期初餘額：id 由帳戶決定，兩台裝置同時第一次設定時 D1 的主鍵擋下後送出的那台。
func TestOpeningBalanceMustUseTheAccountsOpeningTxID(t *testing.T) {
	in := countInput(openingLedger(), rules.NewTransaction{TxID: "random", Entry: rules.OpeningBalance{Date: "2026-10-01", PaymentAccountID: twdCash.ID, Amount: 1}})
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("期初餘額的 TxID 不是 OpeningTxID 時要回傳錯誤")
	}
}

func TestOpeningBalanceCannotBeDeleted(t *testing.T) {
	before := storedOpening(twdCash.ID, "2026-10-01", 5000)
	h := openingLedger()
	h.MonthTransactions["2026-10"] = []rules.StoredTransaction{before}
	_, err := rules.AssembleCommit(countInput(h, rules.DeleteTransaction{Before: before}))
	assertInputError(t, err, rules.CodeNotDeletable, "")
}

func TestOpeningBalanceCannotMoveToAnotherAccount(t *testing.T) {
	before := storedOpening(twdCash.ID, "2026-10-01", 5000)
	h := openingLedger()
	h.MonthTransactions["2026-10"] = []rules.StoredTransaction{before}
	_, err := rules.AssembleCommit(countInput(h, rules.EditTransaction{Before: before, Entry: rules.OpeningBalance{Date: "2026-10-01", PaymentAccountID: twdBank.ID, Amount: 5000}}))
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "期初餘額不能換到別的付款帳戶")
}
