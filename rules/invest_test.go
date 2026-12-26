package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func buy(date string, amount int64) rules.Transfer {
	return rules.Transfer{Date: date, FromAccountID: "esun", ToAccountID: "broker", Amount: amount}
}

func sell(date string, cost, proceeds int64) rules.Transfer {
	return rules.Transfer{Date: date, FromAccountID: "broker", ToAccountID: "esun", Amount: cost, ToAmount: proceeds}
}

func bought(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := send(t, emptyLedger(t), newTx("buy", buy("2026-11-02", 1000*yen)))
	return l
}

func TestBuyingMovesTheAmountFromTheSettlementAccountToTheInvestmentAccount(t *testing.T) {
	t.Parallel()
	l := bought(t)
	if esun, broker := l.BookBalance("esun"), l.BookBalance("broker"); esun != -1000*yen || broker != 1000*yen {
		t.Errorf("交割帳戶 %d、投資帳戶 %d，要 -1000 和 1000", esun, broker)
	}
}

func TestInvestmentAccountTransfersOnlyWithItsSettlementAccount(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]rules.Transfer{
		"從別的銀行買進":    {Date: day, FromAccountID: "post", ToAccountID: "broker", Amount: yen},
		"從現金買進":      {Date: day, FromAccountID: "cash", ToAccountID: "broker", Amount: yen},
		"賣出到別的銀行":    {Date: day, FromAccountID: "broker", ToAccountID: "post", Amount: 0, ToAmount: yen},
		"買進帶第 2 個金額": {Date: day, FromAccountID: "esun", ToAccountID: "broker", Amount: yen, ToAmount: yen},
	} {
		t.Run(name, func(t *testing.T) {
			err := assemble(bought(t), newTx("tx", e))
			if err == nil {
				t.Fatal("要拒絕")
			}
		})
	}
	_, err := rules.TransferRule(twdBank, broker)
	if err != nil {
		t.Errorf("從交割帳戶買進被擋下：%v", err)
	}
	_, err = rules.TransferRule(post, broker)
	assertInputError(t, err, rules.CodeInvalidPaymentAccount, "投資帳戶只能和它的交割帳戶轉帳")
}

func TestInvestmentAccountCannotRecordExpenseIncomeOrCashCount(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]rules.Entry{
		"支出": rules.Expense{Date: day, SubcategoryID: "lunch", PaymentAccountID: "broker", Amount: yen, Currency: "TWD"},
		"收入": rules.Income{Date: day, SubcategoryID: "dividend", PaymentAccountID: "broker", Amount: yen, Currency: "TWD"},
		"盤點": rules.CashCount{Date: day, PaymentAccountID: "broker"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := assemble(bought(t), newTx("tx", e)); err == nil {
				t.Error("要拒絕")
			}
		})
	}
}

func TestSellingRecordsTheGainOrLossAsMonthlyIncome(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ cost, proceeds, gain int64 }{
		"賺錢": {400 * yen, 500 * yen, 100 * yen},
		"賠錢": {400 * yen, 300 * yen, -100 * yen},
	} {
		t.Run(name, func(t *testing.T) {
			_, l := send(t, bought(t), newTx("sell", sell("2026-11-10", c.cost, c.proceeds)))
			row := rowOf(t, l, "sell")
			if row.SubcategoryID == nil || *row.SubcategoryID != rules.InvestGainLossID || row.SubcatAmount != c.gain {
				t.Errorf("賣出是 %+v，要投資損益 %d", row, c.gain)
			}
			if broker, esun := l.BookBalance("broker"), l.BookBalance("esun"); broker != 600*yen || esun != -1000*yen+c.proceeds {
				t.Errorf("投資帳戶 %d、交割帳戶 %d", broker, esun)
			}
			if _, inc := l.MonthTotals("2026-11"); inc != c.gain {
				t.Errorf("月收入是 %d，要 %d", inc, c.gain)
			}
			back := decoded(t, row)
			if !reflect.DeepEqual(back, sell("2026-11-10", c.cost, c.proceeds)) {
				t.Errorf("還原成 %+v", back)
			}
		})
	}
}

func TestSellingAcceptsZeroCostZeroProceedsAndTheWholeCost(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]rules.Transfer{
		"成本 0": sell(day, 0, 100*yen),
		"實收 0": sell(day, 100*yen, 0),
		"全部賣光": sell(day, 1000*yen, 1200*yen),
	} {
		t.Run(name, func(t *testing.T) {
			if err := assemble(bought(t), newTx("sell", e)); err != nil {
				t.Errorf("被擋下：%v", err)
			}
		})
	}
	_, l := send(t, bought(t), newTx("sell", sell(day, 1000*yen, 1200*yen)))
	if got := l.BookBalance("broker"); got != 0 {
		t.Errorf("全部賣光後成本是 %d，要 0", got)
	}
}

func TestSellingRejectsNegativeAmountsAndCostAboveTheSaleDayCost(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		e    rules.Transfer
		code rules.ErrorCode
	}{
		"成本是負數":     {sell(day, -yen, 100*yen), rules.CodeInvalidSaleCost},
		"實收是負數":     {sell(day, 100*yen, -yen), rules.CodeInvalidToAmount},
		"成本大於賣出日成本": {sell(day, 1001*yen, 100*yen), rules.CodeInvalidSaleCost},
		"買進前就賣出":    {sell("2026-11-01", 100*yen, 100*yen), rules.CodeInvalidSaleCost},
	} {
		t.Run(name, func(t *testing.T) {
			err := assemble(bought(t), newTx("sell", c.e))
			assertInputError(t, err, c.code, "")
		})
	}
}

func TestSellingCountsSameDayChangesInTheSameCommit(t *testing.T) {
	t.Parallel()
	err := assemble(emptyLedger(t), newTx("sell", sell(day, 300*yen, 0)), newTx("buy", buy(day, 300*yen)))
	if err != nil {
		t.Errorf("同一次送出的買進沒算進成本：%v", err)
	}
}

func TestEditingASaleExcludesItsOwnCost(t *testing.T) {
	t.Parallel()
	_, l := send(t, bought(t), newTx("sell", sell(day, 600*yen, 700*yen)))
	if err := assemble(l, rules.EditTransaction{TxID: "sell", Entry: sell(day, 1000*yen, 700*yen)}); err != nil {
		t.Errorf("改成全部賣光被擋下：%v", err)
	}
}

func TestArchivingASettlementAccountInUseIsRefused(t *testing.T) {
	t.Parallel()
	archived := twdBank
	archived.Archived = true
	err := assemble(emptyLedger(t), rules.SavePaymentAccount{Account: archived})
	assertInputError(t, err, rules.CodeAccountInUse, "")
	closed := broker
	closed.Archived = true
	if err := assemble(emptyLedger(t), rules.SavePaymentAccount{Account: closed}, rules.SavePaymentAccount{Account: archived}); err != nil {
		t.Errorf("投資帳戶封存後，交割帳戶仍不能封存：%v", err)
	}
}

func TestBuyingRejectsANegativeAmount(t *testing.T) {
	t.Parallel()
	assertInputError(t, assemble(emptyLedger(t), newTx("buy", buy(day, -yen))), rules.CodeInvalidAmount, "")
}

func TestChangingABuyThatALaterSaleNeedsIsRefused(t *testing.T) {
	t.Parallel()
	_, l := send(t, bought(t), newTx("sell", sell(day, 1000*yen, 1200*yen)))
	for name, c := range map[string]rules.Change{
		"刪除買進": rules.DeleteTransaction{TxID: "buy"},
		"買進改少": rules.EditTransaction{TxID: "buy", Entry: buy("2026-11-02", 500*yen)},
		"買進改晚": rules.EditTransaction{TxID: "buy", Entry: buy("2026-11-20", 1000*yen)},
	} {
		t.Run(name, func(t *testing.T) {
			assertInputError(t, assemble(l, c), rules.CodeInvalidSaleCost, "")
		})
	}
	if err := assemble(l, rules.EditTransaction{TxID: "buy", Entry: buy("2026-11-02", 1500*yen)}); err != nil {
		t.Errorf("買進改多被擋下：%v", err)
	}
}

func TestChangingABuyChecksLaterSalesFromTheWriteContext(t *testing.T) {
	t.Parallel()
	_, l := send(t, bought(t), newTx("sell", sell(day, 1000*yen, 1200*yen)))
	in := rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "buy"}}, Now: now, Ctx: rules.WriteContext{
		Targets:        map[string]rules.TransactionRow{"buy": rowOf(t, l, "buy")},
		BalancesBefore: map[rules.BalanceKey]int64{{AccountID: "broker", Date: day, ExcludeTxID: "sell"}: 1000 * yen},
		LaterSales:     map[string][]rules.TransactionRow{"broker": {rowOf(t, l, "sell")}},
	}}
	_, err := rules.NewLedger(1, testSettings()).Assemble(in)
	assertInputError(t, err, rules.CodeInvalidSaleCost, "")
}
