package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func openingOf(account, date string, amount, orig int64) rules.NewTransaction {
	return rules.NewTransaction{TxID: rules.OpeningTxID(account), Entry: rules.OpeningBalance{Date: date, PaymentAccountID: account, Amount: amount, OrigAmount: orig}}
}

func TestOpeningBalanceIsOnePostingOnThePaymentAccount(t *testing.T) {
	_, l := send(t, emptyLedger(t), openingOf(twdCash.ID, "2026-10-01", 5000, 0))
	assertOnePosting(t, l, "opening-balance-cash", twdCash.ID, 5000)
	row, _ := l.Transaction("opening-balance-cash")
	if row.Kind != "opening_balance" || row.Item != "期初餘額" || row.Date != "2026-10-01" {
		t.Errorf("交易列是 %+v", row.TransactionRow)
	}
	if got := bookBalance(t, l, "2026-10-01"); got != 5000 {
		t.Errorf("開帳日的帳上餘額是 %d，要 5000", got)
	}
}

func assertOnePosting(t *testing.T, l rules.Ledger, txID, account string, amount int64) {
	t.Helper()
	tx, _ := l.Transaction(txID)
	if len(tx.Postings) != 1 {
		t.Fatalf("期初餘額只有 1 筆分錄，收到 %+v", tx.Postings)
	}
	p := tx.Postings[0]
	if p.PaymentAccountID == nil || *p.PaymentAccountID != account || p.SubcategoryID != nil || p.Amount != amount || p.OrigAmount != nil {
		t.Errorf("分錄是 %+v，要 %s %+d", p, account, amount)
	}
}

func TestOpeningBalanceCanBeNegative(t *testing.T) {
	_, l := send(t, emptyLedger(t), openingOf(twdBank.ID, "2026-10-01", -1200, 0))
	assertOnePosting(t, l, rules.OpeningTxID(twdBank.ID), twdBank.ID, -1200)
}

func openedAt(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := send(t, emptyLedger(t), openingOf(twdCash.ID, "2026-10-01", 5000, 0))
	return l
}

func TestSettingTheOpeningBalanceAgainEditsTheSameTransaction(t *testing.T) {
	id := rules.OpeningTxID(twdCash.ID)
	commit, _ := send(t, openedAt(t), rules.EditTransaction{TxID: id, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: twdCash.ID, Amount: 4321}, SeenVersion: 1})
	if *commit.Targets[0].Version != 1 || commit.Targets[0].TxID != id {
		t.Errorf("目標交易是 %+v，要讀取時的期初餘額", commit.Targets[0])
	}
	assertAudit(t, auditOf(t, commit, id), map[string][2]string{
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
			assertInputError(t, assemble(emptyLedger(t), c.opening), c.code, "")
		})
	}
}

func TestArchivedAccountCanHaveAnOpeningBalance(t *testing.T) {
	s := testSettings()
	s.PaymentAccounts[0].Archived = true
	send(t, ledgerOf(t, s), openingOf(twdCash.ID, "2026-10-01", 5000, 0))
}

func TestOpeningBalanceMustUseTheAccountsOpeningTxID(t *testing.T) {
	err := assemble(emptyLedger(t), rules.NewTransaction{TxID: "random", Entry: rules.OpeningBalance{Date: "2026-10-01", PaymentAccountID: twdCash.ID, Amount: 1}})
	if err == nil {
		t.Error("期初餘額的 TxID 不是 OpeningTxID 時要回傳錯誤")
	}
}

func TestOpeningBalanceCannotBeDeleted(t *testing.T) {
	err := assemble(openedAt(t), rules.DeleteTransaction{TxID: rules.OpeningTxID(twdCash.ID), SeenVersion: 1})
	assertInputError(t, err, rules.CodeNotDeletable, "")
}

func TestOpeningBalanceCannotMoveToAnotherAccount(t *testing.T) {
	err := assemble(openedAt(t), rules.EditTransaction{TxID: rules.OpeningTxID(twdCash.ID), Entry: rules.OpeningBalance{Date: "2026-10-01", PaymentAccountID: twdBank.ID, Amount: 5000}, SeenVersion: 1})
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "期初餘額不能換到別的付款帳戶")
}
