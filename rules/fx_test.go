package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const (
	twd = 1000
	yen = 1000
	usd = 1000
)

var fxNow = time.Date(2027, 12, 1, 9, 0, 0, 0, time.UTC)

type market = map[string]map[string]int64

func jpyOn(date string, rate int64) market {
	return market{"JPY": {date: rate}}
}

func fxSettings() rules.Settings {
	s := testSettings()
	s.Subcategories = append(s.Subcategories,
		rules.Subcategory{ID: "fx-gain-loss", CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true})
	return s
}

func fxLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return ledgerOf(t, fxSettings())
}

func fxSend(t *testing.T, l rules.Ledger, rates market, changes ...rules.Change) (rules.Commit, rules.Ledger) {
	t.Helper()
	return sendInput(t, l, rules.AssembleInput{
		Changes: changes,
		Now:     fxNow.Add(time.Duration(l.Version()) * time.Minute),
		Rates:   rules.Rates{Market: rates},
		Actor:   "iphone",
	})
}

func exchangeIn(date string, home, orig int64) rules.Transfer {
	return rules.Transfer{Date: date, Item: "換匯", FromAccountID: "post", ToAccountID: "cash-jpy", Amount: home, ToAmount: orig}
}

func exchangeInto(id, date string, home, orig int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: exchangeIn(date, home, orig)}
}

func fxLunch(date, account string, orig int64) rules.Expense {
	return rules.Expense{Date: date, Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: account, Amount: orig, Currency: "JPY"}
}

func payLunch(id, date string, orig int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: fxLunch(date, "cash-jpy", orig)}
}

type fxPosting struct {
	account, subcategory string
	amount, orig         int64
	rate                 int64
	estimate             bool
}

func assertFxPostings(t *testing.T, l rules.Ledger, txID string, want []fxPosting) {
	t.Helper()
	tx, ok := l.Transaction(txID)
	if !ok {
		t.Fatalf("記憶體帳本沒有交易 %s", txID)
	}
	var got []fxPosting
	var sum int64
	for _, p := range tx.Postings {
		g := fxPosting{amount: p.Amount, estimate: p.IsEstimate}
		if p.PaymentAccountID != nil {
			g.account = *p.PaymentAccountID
		}
		if p.SubcategoryID != nil {
			g.subcategory = *p.SubcategoryID
		}
		if p.OrigAmount != nil {
			g.orig = *p.OrigAmount
		}
		if p.FxRate != nil {
			g.rate = *p.FxRate
		}
		got = append(got, g)
		sum += p.Amount
	}
	if sum != 0 {
		t.Errorf("分錄加總是 %d，要 0", sum)
	}
	if len(got) != len(want) {
		t.Fatalf("分錄是 %+v，要 %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("分錄是 %+v，要 %+v", got, want)
			return
		}
	}
}

func homeOf(t *testing.T, l rules.Ledger, txID string) int64 {
	t.Helper()
	tx, _ := l.Transaction(txID)
	for _, p := range tx.Postings {
		if p.SubcategoryID != nil {
			return p.Amount
		}
	}
	t.Fatalf("交易 %s 沒有子類別的分錄", txID)
	return 0
}

func TestForeignExpenseIsValuedAtTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-04-02", 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 290 * twd, orig: 1000 * yen, rate: 29_000_000},
		{account: "cash-jpy", amount: -290 * twd, orig: -1000 * yen, rate: 29_000_000},
	})
}

func TestFxCostIsTheMovingWeightedAverage(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-02-02", 14500*twd, 50000*yen),
		exchangeInto("ex2", "2027-02-03", 8100*twd, 30000*yen),
	)
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-02-04", 1000*yen))
	if got := homeOf(t, l, "pay"); got != 282_500 {
		t.Errorf("台幣金額是 %d，要 282500", got)
	}
}

func TestFxCostAccumulatesByTransactionDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-05-01", 14500*twd, 50000*yen),
		exchangeInto("ex2", "2027-05-10", 8100*twd, 30000*yen),
	)
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-05-05", 1000*yen))
	if got := homeOf(t, l, "pay"); got != 290*twd {
		t.Errorf("台幣金額是 %d，要 290000", got)
	}
}

func TestSpendingTheWholeBalanceUsesUpTheWholeCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-06", 1000*twd, 3333*yen))
	_, l = fxSend(t, l, nil,
		payLunch("pay1", "2027-04-07", 1111*yen),
		payLunch("pay2", "2027-04-07", 1111*yen),
		payLunch("pay3", "2027-04-07", 1111*yen),
	)
	var sum int64
	for _, id := range []string{"pay1", "pay2", "pay3"} {
		sum += homeOf(t, l, id)
	}
	if sum != 1000*twd {
		t.Errorf("3 筆的台幣金額加起來是 %d，要 1000000", sum)
	}
	if pool, _ := l.FxCost("JPY", "2027-04-07"); pool != (rules.FxPool{}) {
		t.Errorf("用完後的池是 %+v，要原幣餘額和台幣成本都是 0", pool)
	}
}

func TestForeignExpenseWithoutFxCostIsEstimatedAtTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-04-03", 21_340_000), payLunch("pay", "2027-04-03", 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 213_400, orig: 1000 * yen, rate: 21_340_000, estimate: true},
		{account: "cash-jpy", amount: -213_400, orig: -1000 * yen, rate: 21_340_000, estimate: true},
	})
}

func TestOnlyThePartOverThePoolIsEstimatedAtTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-04", 290*twd, 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-04-05", 21_340_000), payLunch("pay", "2027-04-05", 2000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 503_400, orig: 2000 * yen, rate: 25_170_000, estimate: true},
		{account: "cash-jpy", amount: -503_400, orig: -2000 * yen, rate: 25_170_000, estimate: true},
	})
}

func TestForeignExpenseWithoutAnyRateIsAPendingEstimate(t *testing.T) {
	commit, l := fxSend(t, fxLedger(t), nil, payLunch("pay", "2027-04-08", 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 0, orig: 1000 * yen, estimate: true},
		{account: "cash-jpy", amount: 0, orig: -1000 * yen, estimate: true},
	})
	for _, p := range commit.Rows.Postings {
		if p.FxRate != nil {
			t.Errorf("匯率是 %v，要 null", *p.FxRate)
		}
	}
}

func TestNewForeignExpenseAuditRecordsTheHomeAmount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 14500*twd, 50000*yen))
	commit, _ := fxSend(t, l, nil, payLunch("pay", "2027-04-02", 1000*yen))
	got := auditOf(t, commit, "pay")
	for field, want := range map[string]string{"amount": "1000000", "currency": `"JPY"`, "homeAmount": "290000"} {
		if got[field][1] != want {
			t.Errorf("%s 的新值是 %s，要 %s", field, got[field][1], want)
		}
	}
}
