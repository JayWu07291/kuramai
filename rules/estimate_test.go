package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func cardLunch(date, currency string, orig int64) rules.Expense {
	return rules.Expense{
		Date: date, Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodCard, Amount: orig, Currency: currency,
	}
}

func payByCard(id, date, currency string, orig int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: cardLunch(date, currency, orig)}
}

func TestEstimatedExpenseIsTheOriginalAmountTimesTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-01-03", 21_340_000), payByCard("pay", "2027-01-03", "JPY", 180*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38_412, orig: 180 * yen, rate: 21_340_000, estimate: true},
		{account: "esun", amount: -38_412, orig: -180 * yen, rate: 21_340_000, estimate: true},
	})
}

func TestEstimateRoundsBothSidesOfAHalfTheSameWay(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), market{"USD": {"2027-01-04": 3_250_000_000}}, payByCard("pay", "2027-01-04", "USD", 5))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 163, orig: 5, rate: 3_260_000_000, estimate: true},
		{account: "esun", amount: -163, orig: -5, rate: 3_260_000_000, estimate: true},
	})
}

func TestEstimateWithoutARateIsPending(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-06-01", "JPY", 180*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 0, orig: 180 * yen, estimate: true},
		{account: "esun", amount: 0, orig: -180 * yen, estimate: true},
	})
	pay, _ := l.Transaction("pay")
	for _, p := range pay.Postings {
		if p.FxRate != nil {
			t.Errorf("匯率是 %v，要 null", *p.FxRate)
		}
	}
}

func TestForeignIncomeIntoATwdBankIsAnEstimate(t *testing.T) {
	refund := rules.Income{Date: "2027-03-01", Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500 * yen, Currency: "JPY"}
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-03-01", 21_340_000), rules.NewTransaction{TxID: "refund", Entry: refund})
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "esun", amount: 106_700, orig: 500 * yen, rate: 21_340_000, estimate: true},
		{subcategory: "salary", amount: -106_700, orig: -500 * yen, rate: 21_340_000, estimate: true},
	})
}

func cardLunchAt(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-12-01", 21_340_000), payByCard("pay", "2027-12-01", "JPY", 180*yen))
	return l
}

func TestEditingAnEstimateRecomputesItAtTheMarketRate(t *testing.T) {
	commit, l := fxSend(t, cardLunchAt(t), jpyOn("2027-12-01", 21_340_000),
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-12-01", "JPY", 1000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 213_400 {
		t.Errorf("台幣金額是 %d，要 213400", got)
	}
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"amount": {"180000", "1000000"}, "homeAmount": {"38412", "213400"}})
}

func TestEditingAnEstimateBackToTwdIsNoLongerAnEstimate(t *testing.T) {
	_, l := fxSend(t, cardLunchAt(t), nil, rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-12-01", "TWD", 40*twd), SeenVersion: 1})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 40 * twd},
		{account: "esun", amount: -40 * twd},
	})
}

func TestFillingAPendingEstimateUsesTheMarketRateOfTheTransactionDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-07-01", "JPY", 180*yen))
	pending, _ := l.Transaction("pay")
	commit, l := fxSend(t, l, jpyOn("2027-07-01", 21_340_000), rules.FillEstimate{TxID: "pay"})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38_412, orig: 180 * yen, rate: 21_340_000, estimate: true},
		{account: "esun", amount: -38_412, orig: -180 * yen, rate: 21_340_000, estimate: true},
	})
	if len(commit.Targets) != 0 {
		t.Errorf("targets 是 %+v，補算的交易不是目標交易", commit.Targets)
	}
	if len(commit.Rows.Transactions) != 1 || commit.Rows.Transactions[0].UpdatedAt != pending.UpdatedAt {
		t.Errorf("交易列是 %+v，要照讀到的內容送出 1 列", commit.Rows.Transactions)
	}
	if filled, _ := l.Transaction("pay"); filled.Version != 1 || filled.PendingFill {
		t.Errorf("補算後的版本是 %d、待補算是 %v，要 1 和 false", filled.Version, filled.PendingFill)
	}
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"homeAmount": {"0", "38412"}})
	if r := commit.Rows.AuditLog[0].Reason; r != "估算金額補算" {
		t.Errorf("稽核紀錄的原因是 %s，要 估算金額補算", r)
	}
}

func TestFillingAPendingForeignIncomeAddsItToThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-07-01", 14500*twd, 50000*yen),
		rules.NewTransaction{TxID: "pending", Entry: refundOf("2027-07-02", 10000*yen)},
		payLunch("later", "2027-08-01", 1000*yen),
	)
	if got := homeOf(t, l, "later"); got != 290*twd {
		t.Fatalf("補算前 8/1 的付款是 %d，要 290000：待補算的外幣收入不進池", got)
	}
	commit, l := fxSend(t, l, jpyOn("2027-07-02", 21_340_000), rules.FillEstimate{TxID: "pending"})
	assertFxPostings(t, l, "pending", []fxPosting{
		{account: "cash-jpy", amount: 2134 * twd, orig: 10000 * yen, rate: 21_340_000},
		{subcategory: "salary", amount: -2134 * twd, orig: -10000 * yen, rate: 21_340_000},
	})
	if got := homeOf(t, l, "later"); got != 277_233 {
		t.Errorf("8/1 的付款是 %d，要 277233", got)
	}
	if len(commit.Targets) != 0 {
		t.Errorf("targets 是 %+v，補算的交易和連帶交易都不是目標交易", commit.Targets)
	}
	assertAudit(t, auditOf(t, commit, "pending"), map[string][2]string{"homeAmount": {"0", "2134000"}})
	assertAudit(t, auditOf(t, commit, "later"), map[string][2]string{"homeAmount": {"290000", "277233"}})
	for _, r := range commit.Rows.AuditLog {
		want := map[string]string{"pending": "估算金額補算", "later": "換匯成本重算"}[r.TxID]
		if r.Reason != want {
			t.Errorf("%s 的稽核紀錄的原因是 %s，要 %s", r.TxID, r.Reason, want)
		}
	}
}

func TestFillingWithoutTheRateOfTheTransactionDateIsMissingARequiredRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-07-01", "JPY", 180*yen))
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.FillEstimate{TxID: "pay"}}, Now: fxNow, Actor: "iphone",
		Rates: rules.Rates{Market: jpyOn("2027-07-02", 21_340_000)}})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-07-01", Required: true})
}

func TestFillingATransactionThatIsNotPendingSendsNothing(t *testing.T) {
	commit, _ := fxSend(t, cardLunchAt(t), jpyOn("2027-12-01", 22_000_000), rules.FillEstimate{TxID: "pay"})
	if n := len(commit.Rows.Transactions) + len(commit.Rows.Postings) + len(commit.Rows.AuditLog); n != 0 {
		t.Errorf("送出了 %+v，要沒有內容", commit.Rows)
	}
}

func TestFillingATransactionThatIsAlsoEditedIsADuplicate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-07-01", "JPY", 180*yen))
	err := assemble(l,
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-07-01", "JPY", 200*yen), SeenVersion: 1},
		rules.FillEstimate{TxID: "pay"},
	)
	if _, ok := err.(*rules.DuplicateError); !ok {
		t.Errorf("錯誤是 %v，要 *DuplicateError", err)
	}
}

func TestFillingKeepsTheRateOfAnEarlierEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-06-01", 21_000_000), payLunch("earlier", "2027-06-01", 1000*yen))
	_, l = fxSend(t, l, nil, payLunch("pending", "2027-07-01", 1000*yen))
	commit, l := fxSend(t, l, jpyOn("2027-07-01", 21_340_000), rules.FillEstimate{TxID: "pending"})
	for _, p := range commit.Rows.Postings {
		if p.TxID == "earlier" {
			t.Errorf("6/1 的估算成為連帶交易：%+v，要沿用 0.21", p)
		}
	}
	if got := homeOf(t, l, "pending"); got != 213_400 {
		t.Errorf("7/1 的台幣金額是 %d，要 213400", got)
	}
}

func TestEditingAnEstimateWithoutTheRateKeepsTheStoredRate(t *testing.T) {
	e := cardLunch("2027-12-01", "JPY", 180*yen)
	e.Note = "一蘭"
	_, l := fxSend(t, cardLunchAt(t), nil, rules.EditTransaction{TxID: "pay", Entry: e, SeenVersion: 1})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38_412, orig: 180 * yen, rate: 21_340_000, estimate: true},
		{account: "esun", amount: -38_412, orig: -180 * yen, rate: 21_340_000, estimate: true},
	})
}
