package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 估算金額（GLOSSARY「估算金額」）：台幣銀行帳戶付或收外幣，依交易日的市場匯率換算。
// 金額照搬舊 TS（worker/test/fx.test.ts），原幣改成百分之一單位。

// cardLunch 是用玉山（台幣銀行帳戶）刷卡付 orig（百分之一單位）的午餐。
func cardLunch(date, currency string, orig int64) rules.Expense {
	return rules.Expense{
		Date: date, Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodCard, Amount: orig, Currency: currency,
	}
}

func payByCard(id, date, currency string, orig int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: cardLunch(date, currency, orig)}
}

// fx.test.ts「台幣金額是原幣金額乘上交易日匯率，四捨五入成整數，並標成估算」：180 × 0.2134 = 38.412。
func TestEstimatedExpenseIsTheOriginalAmountTimesTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-01-03", 21_340_000), payByCard("pay", "2027-01-03", "JPY", 180*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38, orig: 180 * yen, rate: 21_111_111, estimate: true},
		{account: "esun", amount: -38, orig: -180 * yen, rate: 21_111_111, estimate: true},
	})
}

// fx.test.ts「剛好在 .5 時正負兩邊一樣進位，分錄仍然平衡」：50 × 32.49 = 1624.5。
func TestEstimateRoundsBothSidesOfAHalfTheSameWay(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), market{"USD": {"2027-01-04": 3_249_000_000}}, payByCard("pay", "2027-01-04", "USD", 50*100))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 1625, orig: 50 * 100, rate: 3_250_000_000, estimate: true},
		{account: "esun", amount: -1625, orig: -50 * 100, rate: 3_250_000_000, estimate: true},
	})
}

// fx.test.ts「匯率模組失敗時，交易照樣存入，估算金額先留空，也不計入月支出」：
// 沒有那一天的匯率時，台幣金額先記 0、匯率是 null，標成估算，等補算。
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

// foreign-income.test.ts「存進台幣帳戶是估算金額」：500 日圓退稅存進玉山，500 × 0.2134 = 106.7。
func TestForeignIncomeIntoATwdBankIsAnEstimate(t *testing.T) {
	refund := rules.Income{Date: "2027-03-01", Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500 * yen, Currency: "JPY"}
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-03-01", 21_340_000), rules.NewTransaction{TxID: "refund", Entry: refund})
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "esun", amount: 107, orig: 500 * yen, rate: 21_400_000, estimate: true},
		{subcategory: "salary", amount: -107, orig: -500 * yen, rate: 21_400_000, estimate: true},
	})
}

// cardLunchAt 是記憶體帳本：2027-12-01 用玉山刷 180 日圓的午餐，依 0.2134 估算成 38。
func cardLunchAt(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-12-01", 21_340_000), payByCard("pay", "2027-12-01", "JPY", 180*yen))
	return l
}

// fx.test.ts「改原幣金額時重算估算金額，彙總跟著調整」：180 日圓改成 1,000 日圓，38 → 213。
func TestEditingAnEstimateRecomputesItAtTheMarketRate(t *testing.T) {
	commit, l := fxSend(t, cardLunchAt(t), jpyOn("2027-12-01", 21_340_000),
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-12-01", "JPY", 1000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 213 {
		t.Errorf("台幣金額是 %d，要 213", got)
	}
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"amount": {"18000", "100000"}, "homeAmount": {"38", "213"}})
}

// fx.test.ts「改回台幣時金額就是輸入的金額，不再是估算」。
func TestEditingAnEstimateBackToTwdIsNoLongerAnEstimate(t *testing.T) {
	_, l := fxSend(t, cardLunchAt(t), nil, rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-12-01", "TWD", 40), SeenVersion: 1})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 40},
		{account: "esun", amount: -40},
	})
}

// 驗收 1：補算時，取得匯率後估算金額算出台幣金額，分錄加總為 0。
// 補算的交易不是目標交易：使用者沒有改它，版本不變，和連帶交易相同。交易列照讀到的內容送出。
func TestFillingAPendingEstimateUsesTheMarketRateOfTheTransactionDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-07-01", "JPY", 180*yen))
	pending, _ := l.Transaction("pay")
	commit, l := fxSend(t, l, jpyOn("2027-07-01", 21_340_000), rules.FillEstimate{TxID: "pay"})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38, orig: 180 * yen, rate: 21_111_111, estimate: true},
		{account: "esun", amount: -38, orig: -180 * yen, rate: 21_111_111, estimate: true},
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
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"homeAmount": {"0", "38"}})
	if r := commit.Rows.AuditLog[0].Reason; r != "估算金額補算" {
		t.Errorf("稽核紀錄的原因是 %s，要 估算金額補算", r)
	}
}

// 驗收 2：補算時，受影響的月彙總和換匯成本一起更新。
// 7/1 郵局 14,500 台幣換 50,000 日圓。7/2 退稅 10,000 日圓存進現金（JPY）時沒有匯率：台幣金額先記 0，是待補算，不進池。
// 補算前，8/1 的付款依換匯成本 14500 ÷ 50000 算成 290。補算 7/2 為 10000 × 0.2134 = 2,134 後，退稅進池，
// 換匯成本變成 (14500 + 2134) ÷ 60000，8/1 的付款成為連帶交易，改成 277。
func TestFillingAPendingForeignIncomeAddsItToThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-07-01", 14500, 50000*yen),
		rules.NewTransaction{TxID: "pending", Entry: refundOf("2027-07-02", 10000*yen)},
		payLunch("later", "2027-08-01", 1000*yen),
	)
	if got := homeOf(t, l, "later"); got != 290 {
		t.Fatalf("補算前 8/1 的付款是 %d，要 290：待補算的外幣收入不進池", got)
	}
	commit, l := fxSend(t, l, jpyOn("2027-07-02", 21_340_000), rules.FillEstimate{TxID: "pending"})
	assertFxPostings(t, l, "pending", []fxPosting{
		{account: "cash-jpy", amount: 2134, orig: 10000 * yen, rate: 21_340_000},
		{subcategory: "salary", amount: -2134, orig: -10000 * yen, rate: 21_340_000},
	})
	if got := homeOf(t, l, "later"); got != 277 {
		t.Errorf("8/1 的付款是 %d，要 277", got)
	}
	if len(commit.Targets) != 0 {
		t.Errorf("targets 是 %+v，補算的交易和連帶交易都不是目標交易", commit.Targets)
	}
	assertAudit(t, auditOf(t, commit, "pending"), map[string][2]string{"homeAmount": {"0", "2134"}})
	assertAudit(t, auditOf(t, commit, "later"), map[string][2]string{"homeAmount": {"290", "277"}})
	for _, r := range commit.Rows.AuditLog {
		want := map[string]string{"pending": "估算金額補算", "later": "換匯成本重算"}[r.TxID]
		if r.Reason != want {
			t.Errorf("%s 的稽核紀錄的原因是 %s，要 %s", r.TxID, r.Reason, want)
		}
	}
}

// 補算的市場匯率是必要的項目：呼叫方沒有帶交易日的匯率時，組裝回「缺少」。
func TestFillingWithoutTheRateOfTheTransactionDateIsMissingARequiredRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-07-01", "JPY", 180*yen))
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.FillEstimate{TxID: "pay"}}, Now: fxNow, Actor: "iphone",
		Rates: rules.Rates{Market: jpyOn("2027-07-02", 21_340_000)}})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-07-01", Required: true})
}

// 已經不是待補算的交易，補算不送出任何內容。
func TestFillingATransactionThatIsNotPendingSendsNothing(t *testing.T) {
	commit, _ := fxSend(t, cardLunchAt(t), jpyOn("2027-12-01", 22_000_000), rules.FillEstimate{TxID: "pay"})
	if n := len(commit.Rows.Transactions) + len(commit.Rows.Postings) + len(commit.Rows.AuditLog); n != 0 {
		t.Errorf("送出了 %+v，要沒有內容", commit.Rows)
	}
}

// 同一筆交易不能在一次送出中同時是修改的目標和補算的交易。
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

// 補算只帶那一筆交易日的匯率。同幣別中更早已經用市場匯率估算的交易，沿用記憶體帳本中的匯率，不會被改回 0。
// 6/1 已經依 0.21 估算成 210；補算 7/1 時 Rates 只有 7/1 的匯率。
func TestFillingKeepsTheRateOfAnEarlierEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-06-01", 21_000_000), payLunch("earlier", "2027-06-01", 1000*yen))
	_, l = fxSend(t, l, nil, payLunch("pending", "2027-07-01", 1000*yen))
	commit, l := fxSend(t, l, jpyOn("2027-07-01", 21_340_000), rules.FillEstimate{TxID: "pending"})
	for _, p := range commit.Rows.Postings {
		if p.TxID == "earlier" {
			t.Errorf("6/1 的估算成為連帶交易：%+v，要沿用 0.21", p)
		}
	}
	if got := homeOf(t, l, "pending"); got != 213 {
		t.Errorf("7/1 的台幣金額是 %d，要 213", got)
	}
}

// 修改已經補算的估算（例如只改備註）時，Rates 沒有那一天的匯率，沿用記憶體帳本中的匯率，不會回到還沒補算。
func TestEditingAnEstimateWithoutTheRateKeepsTheStoredRate(t *testing.T) {
	e := cardLunch("2027-12-01", "JPY", 180*yen)
	e.Note = "一蘭"
	_, l := fxSend(t, cardLunchAt(t), nil, rules.EditTransaction{TxID: "pay", Entry: e, SeenVersion: 1})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38, orig: 180 * yen, rate: 21_111_111, estimate: true},
		{account: "esun", amount: -38, orig: -180 * yen, rate: 21_111_111, estimate: true},
	})
}
