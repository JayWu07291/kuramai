package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func settledBy(e rules.Entry, home int64) rules.Entry {
	switch e := e.(type) {
	case rules.Expense:
		e.SettledHomeAmount = &home
		return e
	case rules.Income:
		e.SettledHomeAmount = &home
		return e
	}
	return e
}

func assembleExactly(t *testing.T, l rules.Ledger, changes ...rules.Change) (rules.Commit, rules.Ledger) {
	t.Helper()
	c, err := l.Assemble(rules.AssembleInput{Changes: changes, Now: now, Rates: rules.Rates{}})
	if err != nil {
		t.Fatalf("不帶匯率組裝失敗：%v", err)
	}
	return c, l.Apply(c, l.Version()+1)
}

func assertReplayed(t *testing.T, l rules.Ledger) {
	t.Helper()
	replayed, err := rules.Replay(l.Version(), l.Settings(), l.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	if d := rules.Diff(l, replayed); len(d) != 0 {
		t.Errorf("重放和組裝不同：%v", d)
	}
}

func TestSettlingAnEstimateRecordsTheActualAmountAndRecountsLaterCounts(t *testing.T) {
	t.Parallel()
	remit := cardYen(1000 * yen)
	remit.PaymentMethod = rules.MethodRemit
	income := rules.Income{Date: day, SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 1000 * yen, Currency: "JPY"}
	for name, c := range map[string]struct {
		entry   rules.Entry
		settled int64
		account int64
	}{
		"刷卡":     {cardYen(1000 * yen), 215 * yen, -215 * yen},
		"匯款":     {remit, 230 * yen, -230 * yen},
		"刷卡負數退款": {cardYen(-1000 * yen), -198 * yen, 198 * yen},
		"刷卡 0 元": {cardYen(1000 * yen), 0, 0},
		"收入":     {income, 190 * yen, 190 * yen},
		"收入負數":   {income, -190 * yen, -190 * yen},
		"收入 0 元": {income, 0, 0},
	} {
		for source, rates := range map[string]rules.Rates{"已有市場匯率": jpyRate(), "待補算": {}} {
			t.Run(name+"／"+source, func(t *testing.T) {
				t.Parallel()
				_, l := sendInput(t, opened(t, "esun", "2026-11-01"), rules.AssembleInput{Changes: []rules.Change{newTx("tx", c.entry)}, Now: now, Rates: rates})
				_, l = send(t, l, newTx("count", rules.CashCount{Date: "2026-11-20", PaymentAccountID: "esun", ActualAmount: 500 * yen}))
				before := rowOf(t, l, "tx")
				if pending := source == "待補算"; !before.IsEstimate || before.PendingFill != pending || (before.MarketRate == nil) != pending {
					t.Fatalf("核銷前是 %+v", before)
				}

				commit, l := assembleExactly(t, l, rules.EditTransaction{TxID: "tx", Entry: settledBy(c.entry, c.settled)})
				row := rowOf(t, l, "tx")
				if got, want := derivedOf(row), (derived{account: c.account, subcat: c.settled}); got != want {
					t.Errorf("衍生欄是 %+v，要 %+v", got, want)
				}
				if row.OrigCurrency != before.OrigCurrency || row.OrigAmount != before.OrigAmount || !reflect.DeepEqual(row.MarketRate, before.MarketRate) {
					t.Errorf("核銷後是 %+v，原幣和市場匯率要和 %+v 相同", row, before)
				}
				if got, want := decoded(t, row), settledBy(decoded(t, before), c.settled); !reflect.DeepEqual(got, want) {
					t.Errorf("還原是 %+v，要 %+v", got, want)
				}
				updated := 2
				if c.account == before.AccountDelta {
					updated = 1
				}
				if got := len(commit.Rows.UpdateTransactions); got != updated {
					t.Errorf("更新了 %d 列，要 %d 列", got, updated)
				}
				if count := rowOf(t, l, "count"); count.OrigAmount != 500*yen+c.account {
					t.Errorf("盤點差額是 %d，要 %d", count.OrigAmount, 500*yen+c.account)
				}
				if got := l.BookBalance("esun"); got != 500*yen {
					t.Errorf("帳上餘額是 %d，要實際金額 500", got)
				}
				assertReplayed(t, l)
			})
		}
	}
}

func TestDroppingTheSettledAmountGoesBackToAnEstimate(t *testing.T) {
	t.Parallel()
	for source, c := range map[string]struct {
		rates rules.Rates
		want  derived
	}{
		"已有市場匯率": {jpyRate(), derived{account: -200 * yen, subcat: 200 * yen, estimate: true}},
		"待補算":    {rules.Rates{}, derived{estimate: true, pending: true}},
	} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			_, l := sendInput(t, emptyLedger(t), rules.AssembleInput{Changes: []rules.Change{newTx("tx", cardYen(1000*yen))}, Now: now, Rates: c.rates})
			_, l = assembleExactly(t, l, rules.EditTransaction{TxID: "tx", Entry: settledBy(cardYen(1000*yen), 215*yen)})
			_, l = assembleExactly(t, l, rules.EditTransaction{TxID: "tx", Entry: cardYen(1000 * yen)})
			if got := derivedOf(rowOf(t, l, "tx")); got != c.want {
				t.Errorf("衍生欄是 %+v，要 %+v", got, c.want)
			}
			assertReplayed(t, l)
		})
	}
}

func TestOnlyAnEstimateTakesASettledAmount(t *testing.T) {
	t.Parallel()
	epay := cardYen(1000 * yen)
	epay.PaymentMethod, epay.HomeAmount = rules.MethodEPay, 215*yen
	for name, e := range map[string]rules.Entry{
		"台幣支出":        expense(day, "lunch", "esun", 100*yen),
		"台幣收入":        rules.Income{Date: day, SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 100 * yen, Currency: "TWD"},
		"台幣帳戶電子支付付外幣": epay,
		"外幣帳戶支出":      rules.Expense{Date: day, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 1000 * yen, Currency: "JPY"},
		"外幣帳戶收入":      rules.Income{Date: day, SubcategoryID: "salary", PaymentAccountID: "esun-jpy", Amount: 1000 * yen, Currency: "JPY"},
	} {
		for _, home := range []int64{215 * yen, 0} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				err := assemble(emptyLedger(t), newTx("tx", settledBy(e, home)))
				assertInputError(t, err, rules.CodeInvalidHomeAmount, "只有台幣帳戶上的外幣估算交易才能帶核銷後的實際台幣金額")
			})
		}
	}
}
