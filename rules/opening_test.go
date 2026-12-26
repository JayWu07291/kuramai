package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func opened(t *testing.T, account, date string) rules.Ledger {
	t.Helper()
	_, l := send(t, emptyLedger(t), newTx(rules.OpeningTxID(account), rules.OpeningBalance{Date: date, PaymentAccountID: account, Amount: 1000 * yen}))
	return l
}

func TestEveryAccountRejectsTransactionsBeforeItsOpeningDate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		account string
		entry   rules.Entry
	}{
		"台幣銀行支出": {"esun", expense("2026-10-31", "lunch", "esun", 100*yen)},
		"轉入台幣現金": {"cash", rules.Transfer{Date: "2026-10-31", FromAccountID: "esun", ToAccountID: "cash", Amount: 100 * yen}},
		"台幣現金盤點": {"cash", rules.CashCount{Date: "2026-10-31", PaymentAccountID: "cash", ActualAmount: 0}},
	} {
		t.Run(name, func(t *testing.T) {
			err := assemble(opened(t, c.account, "2026-11-01"), newTx("tx", c.entry))
			assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
		})
	}
}

func TestAnOpeningBalanceSentInTheSameCommitAppliesToTheOthers(t *testing.T) {
	t.Parallel()
	err := assemble(emptyLedger(t),
		newTx("tx", expense("2026-10-31", "lunch", "esun", 100*yen)),
		newTx(rules.OpeningTxID("esun"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "esun", Amount: 0}),
	)
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

func TestTheOpeningDateCannotMovePastTheEarliestLiveTransaction(t *testing.T) {
	t.Parallel()
	_, l := send(t, opened(t, "esun", "2026-11-01"), newTx("tx", expense("2026-11-05", "lunch", "esun", 100*yen)))
	err := assemble(l, rules.EditTransaction{TxID: rules.OpeningTxID("esun"), Entry: rules.OpeningBalance{Date: "2026-11-06", PaymentAccountID: "esun", Amount: 1000 * yen}})
	assertInputError(t, err, rules.CodeOpeningAfterTransaction, "")
	if err := assemble(l, rules.EditTransaction{TxID: rules.OpeningTxID("esun"), Entry: rules.OpeningBalance{Date: "2026-11-05", PaymentAccountID: "esun", Amount: 1000 * yen}}); err != nil {
		t.Errorf("開帳日移到最早交易當天被擋下：%v", err)
	}
}

func TestAForeignOpeningBalanceHasNoTwdAmount(t *testing.T) {
	t.Parallel()
	row := sentTransaction(t, emptyLedger(t), rules.OpeningTxID("cash-jpy"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash-jpy", Amount: 1000 * yen})
	if row.AccountDelta != 1000*yen || row.SubcatAmount != 0 || row.OrigCurrency != "JPY" || row.MarketRate != nil {
		t.Errorf("外幣期初餘額是 %+v", row)
	}
}

func TestAnOpeningBalanceCannotBeDeleted(t *testing.T) {
	t.Parallel()
	err := assemble(opened(t, "esun", "2026-11-01"), rules.DeleteTransaction{TxID: rules.OpeningTxID("esun")})
	assertInputError(t, err, rules.CodeNotDeletable, "")
}
