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

// withRate 在 in 加上一個幣別在一天的市場匯率。
func withRate(in rules.CommitInput, currency, date string, rate float64) rules.CommitInput {
	if in.Rates.Market[currency] == nil {
		in.Rates.Market[currency] = map[string]float64{}
	}
	in.Rates.Market[currency][date] = rate
	return in
}

// fx.test.ts「台幣金額是原幣金額乘上交易日匯率，四捨五入成整數，並標成估算」：180 × 0.2134 = 38.412。
func TestEstimatedExpenseIsTheOriginalAmountTimesTheMarketRate(t *testing.T) {
	in := withRate(fxInput(nil, rules.NewTransaction{TxID: "pay", Entry: cardLunch("2027-01-03", "JPY", 180*yen)}), "JPY", "2027-01-03", 0.2134)
	assertFxPostings(t, assemble(t, in), "pay", []fxPosting{
		{subcategory: "lunch", amount: 38, orig: 180 * yen, rate: 0.2134, estimate: true},
		{account: "esun", amount: -38, orig: -180 * yen, rate: 0.2134, estimate: true},
	})
}

// fx.test.ts「剛好在 .5 時正負兩邊一樣進位，分錄仍然平衡」：50 × 32.49 = 1624.5。
func TestEstimateRoundsBothSidesOfAHalfTheSameWay(t *testing.T) {
	in := withRate(fxInput(nil, rules.NewTransaction{TxID: "pay", Entry: cardLunch("2027-01-04", "USD", 50*100)}), "USD", "2027-01-04", 32.49)
	assertFxPostings(t, assemble(t, in), "pay", []fxPosting{
		{subcategory: "lunch", amount: 1625, orig: 50 * 100, rate: 32.49, estimate: true},
		{account: "esun", amount: -1625, orig: -50 * 100, rate: 32.49, estimate: true},
	})
}

// fx.test.ts「估算金額計入月支出」：1000 × 0.2134 = 213.4。
func TestEstimateCountsInTheMonthlySummary(t *testing.T) {
	in := withRate(fxInput(nil, rules.NewTransaction{TxID: "pay", Entry: cardLunch("2027-02-01", "JPY", 1000*yen)}), "JPY", "2027-02-01", 0.2134)
	assertSummary(t, summaryOf(t, assemble(t, in)), map[cell]int64{
		{month: "2027-02", subcategory: "lunch"}: 213,
		{month: "2027-02", account: "esun"}:      -213,
	})
}

// fx.test.ts「匯率模組失敗時，交易照樣存入，估算金額先留空，也不計入月支出」：
// 沒有那一天的匯率時，台幣金額先記 0、匯率是 null，標成估算，等補算。
func TestEstimateWithoutARateIsPending(t *testing.T) {
	commit := assemble(t, fxInput(nil, rules.NewTransaction{TxID: "pay", Entry: cardLunch("2027-06-01", "JPY", 180*yen)}))
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 0, orig: 180 * yen, estimate: true},
		{account: "esun", amount: 0, orig: -180 * yen, estimate: true},
	})
	for _, p := range commit.Rows.Postings {
		if p.FxRate != nil {
			t.Errorf("匯率是 %v，要 null", *p.FxRate)
		}
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-06", subcategory: "lunch"}: 0,
		{month: "2027-06", account: "esun"}:      0,
	})
}

// foreign-income.test.ts「存進台幣帳戶是估算金額」：500 日圓退稅存進玉山，500 × 0.2134 = 106.7。
func TestForeignIncomeIntoATwdBankIsAnEstimate(t *testing.T) {
	refund := rules.Income{Date: "2027-03-01", Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500 * yen, Currency: "JPY"}
	in := withRate(fxInput(nil, rules.NewTransaction{TxID: "refund", Entry: refund}), "JPY", "2027-03-01", 0.2134)
	assertFxPostings(t, assemble(t, in), "refund", []fxPosting{
		{account: "esun", amount: 107, orig: 500 * yen, rate: 0.2134, estimate: true},
		{subcategory: "salary", amount: -107, orig: -500 * yen, rate: 0.2134, estimate: true},
	})
}

// storedCardLunch 是讀到的一筆用玉山刷卡付日圓的午餐。rate 是 0 時是還沒補算的估算：台幣金額 0，匯率 null。
func storedCardLunch(id, date string, orig int64, rate float64) rules.StoredTransaction {
	sub, account, jpy, out, method := "lunch", "esun", "JPY", -orig, rules.MethodCard
	home := int64(0)
	var r *float64
	if rate != 0 {
		home, r = int64(float64(orig)/100*rate+0.5), &rate
	}
	return rules.StoredTransaction{
		ID: id, Kind: "expense", Date: date, Item: "午餐", PaymentMethod: &method, Version: 1,
		CreatedAt: createdOn(date), UpdatedAt: createdOn(date),
		Postings: []rules.StoredPosting{
			{SubcategoryID: &sub, Amount: home, OrigCurrency: &jpy, OrigAmount: &orig, FxRate: r, IsEstimate: true},
			{PaymentAccountID: &account, Amount: -home, OrigCurrency: &jpy, OrigAmount: &out, FxRate: r, IsEstimate: true},
		},
	}
}

// fx.test.ts「改原幣金額時重算估算金額，彙總跟著調整」：180 日圓改成 1,000 日圓，38 → 213。
func TestEditingAnEstimateRecomputesItAtTheMarketRate(t *testing.T) {
	before := storedCardLunch("pay", "2027-12-01", 180*yen, 0.2134)
	in := withRate(fxInput([]rules.StoredTransaction{before},
		rules.EditTransaction{Before: before, Entry: cardLunch("2027-12-01", "JPY", 1000*yen)}), "JPY", "2027-12-01", 0.2134)
	commit := assemble(t, in)
	if got := homeOf(t, commit, "pay"); got != 213 {
		t.Errorf("台幣金額是 %d，要 213", got)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-12", subcategory: "lunch"}: 213,
		{month: "2027-12", account: "esun"}:      -213,
	})
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"amount": {"18000", "100000"}, "homeAmount": {"38", "213"}})
}

// fx.test.ts「改回台幣時金額就是輸入的金額，不再是估算」。
func TestEditingAnEstimateBackToTwdIsNoLongerAnEstimate(t *testing.T) {
	before := storedCardLunch("pay", "2027-12-01", 180*yen, 0.2134)
	commit := assemble(t, fxInput([]rules.StoredTransaction{before},
		rules.EditTransaction{Before: before, Entry: cardLunch("2027-12-01", "TWD", 40)}))
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 40},
		{account: "esun", amount: -40},
	})
}

// 驗收 1：補算時，取得匯率後估算金額算出台幣金額，分錄加總為 0。
// 補算的交易不是目標交易：使用者沒有改它，版本不變，和連帶交易相同。交易列照讀到的內容送出。
func TestFillingAPendingEstimateUsesTheMarketRateOfTheTransactionDate(t *testing.T) {
	pending := storedCardLunch("pay", "2027-07-01", 180*yen, 0)
	in := withRate(fxInput([]rules.StoredTransaction{pending}, rules.FillEstimate{Before: pending}), "JPY", "2027-07-01", 0.2134)
	commit := assemble(t, in)
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38, orig: 180 * yen, rate: 0.2134, estimate: true},
		{account: "esun", amount: -38, orig: -180 * yen, rate: 0.2134, estimate: true},
	})
	if len(commit.Targets) != 0 {
		t.Errorf("targets 是 %+v，補算的交易不是目標交易", commit.Targets)
	}
	if len(commit.Rows.Transactions) != 1 || commit.Rows.Transactions[0].UpdatedAt != pending.UpdatedAt {
		t.Errorf("交易列是 %+v，要照讀到的內容送出 1 列", commit.Rows.Transactions)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-07", subcategory: "lunch"}: 38,
		{month: "2027-07", account: "esun"}:      -38,
	})
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"homeAmount": {"0", "38"}})
	if r := commit.Rows.AuditLog[0].Reason; r != "估算金額補算" {
		t.Errorf("稽核紀錄的原因是 %s，要 估算金額補算", r)
	}
}

// 驗收 2：補算時，受影響的月彙總和換匯成本一起更新。
// 7/1 用現金（JPY）付 1,000 日圓時還沒有換匯成本，也沒有匯率：台幣金額先記 0。7/2 郵局 14,500 台幣換 50,000 日圓。
// 補算前，8/1 的付款依換匯成本 14500 ÷ 49000 算成 296。補算 7/1 為 1000 × 0.2134 = 213 後，
// 換匯成本變成 (14500 − 213) ÷ 49000，8/1 的付款成為連帶交易，改成 292。
func TestFillingAnEstimateOnAForeignAccountRevaluesTheLaterTransactions(t *testing.T) {
	pending := storedFxLunch("pending", "2027-07-01", "cash-jpy", 0, 1000*yen, 0, true)
	for i := range pending.Postings {
		pending.Postings[i].FxRate = nil
	}
	later := storedFxLunch("later", "2027-08-01", "cash-jpy", 296, 1000*yen, 14500.0/49000, false)
	in := withRate(fxInput(
		[]rules.StoredTransaction{pending, storedExchangeIn("ex", "2027-07-02", 14500, 50000*yen), later},
		rules.FillEstimate{Before: pending},
	), "JPY", "2027-07-01", 0.2134)
	commit := assemble(t, in)
	assertFxPostings(t, commit, "pending", []fxPosting{
		{subcategory: "lunch", amount: 213, orig: 1000 * yen, rate: 0.2134, estimate: true},
		{account: "cash-jpy", amount: -213, orig: -1000 * yen, rate: 0.2134, estimate: true},
	})
	if got := homeOf(t, commit, "later"); got != 292 {
		t.Errorf("8/1 的付款是 %d，要 292", got)
	}
	if len(commit.Targets) != 0 {
		t.Errorf("targets 是 %+v，補算的交易和連帶交易都不是目標交易", commit.Targets)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-07", subcategory: "lunch"}: 213,
		{month: "2027-07", account: "cash-jpy"}:  14500 - 213,
		{month: "2027-08", subcategory: "lunch"}: 292,
		{month: "2027-08", account: "cash-jpy"}:  -292,
	})
	assertAudit(t, auditOf(t, commit, "pending"), map[string][2]string{"homeAmount": {"0", "213"}})
	assertAudit(t, auditOf(t, commit, "later"), map[string][2]string{"homeAmount": {"296", "292"}})
	for _, r := range commit.Rows.AuditLog {
		want := map[string]string{"pending": "估算金額補算", "later": "換匯成本重算"}[r.TxID]
		if r.Reason != want {
			t.Errorf("%s 的稽核紀錄的原因是 %s，要 %s", r.TxID, r.Reason, want)
		}
	}
}

// 還沒有那一天的匯率時，補算不送出任何內容：APP 之後再試。
func TestFillingWithoutTheRateOfTheTransactionDateSendsNothing(t *testing.T) {
	pending := storedCardLunch("pay", "2027-07-01", 180*yen, 0)
	in := withRate(fxInput([]rules.StoredTransaction{pending}, rules.FillEstimate{Before: pending}), "JPY", "2027-07-02", 0.2134)
	commit := assemble(t, in)
	if n := len(commit.Rows.Transactions) + len(commit.Rows.Postings) + len(commit.Rows.MonthlySummary) + len(commit.Rows.AuditLog); n != 0 {
		t.Errorf("送出了 %+v，要沒有內容", commit.Rows)
	}
}

// 同一筆交易不能在一次送出中同時是修改的目標和補算的交易。
func TestFillingATransactionThatIsAlsoEditedIsAnError(t *testing.T) {
	pending := storedCardLunch("pay", "2027-07-01", 180*yen, 0)
	in := withRate(fxInput([]rules.StoredTransaction{pending},
		rules.EditTransaction{Before: pending, Entry: cardLunch("2027-07-01", "JPY", 200*yen)},
		rules.FillEstimate{Before: pending},
	), "JPY", "2027-07-01", 0.2134)
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("同一筆交易修改又補算時要回傳錯誤")
	}
}

// 補算只帶那一筆交易日的匯率。同幣別中更早已經用市場匯率估算的交易，沿用讀到的匯率，不會被改回 0。
// 6/1 已經依 0.21 估算成 210；補算 7/1 時 Rates 只有 7/1 的匯率。
func TestFillingKeepsTheRateOfAnEarlierEstimate(t *testing.T) {
	earlier := storedFxLunch("earlier", "2027-06-01", "cash-jpy", 210, 1000*yen, 0.21, true)
	pending := storedFxLunch("pending", "2027-07-01", "cash-jpy", 0, 1000*yen, 0, true)
	for i := range pending.Postings {
		pending.Postings[i].FxRate = nil
	}
	in := withRate(fxInput([]rules.StoredTransaction{earlier, pending}, rules.FillEstimate{Before: pending}), "JPY", "2027-07-01", 0.2134)
	commit := assemble(t, in)
	for _, p := range commit.Rows.Postings {
		if p.TxID == "earlier" {
			t.Errorf("6/1 的估算成為連帶交易：%+v，要沿用 0.21", p)
		}
	}
	if got := homeOf(t, commit, "pending"); got != 213 {
		t.Errorf("7/1 的台幣金額是 %d，要 213", got)
	}
}

// 修改已經補算的估算（例如只改備註）時，Rates 沒有那一天的匯率，沿用讀到的匯率，不會回到還沒補算。
func TestEditingAnEstimateWithoutTheRateKeepsTheStoredRate(t *testing.T) {
	before := storedCardLunch("pay", "2027-12-01", 180*yen, 0.2134)
	e := cardLunch("2027-12-01", "JPY", 180*yen)
	e.Note = "一蘭"
	commit := assemble(t, fxInput([]rules.StoredTransaction{before}, rules.EditTransaction{Before: before, Entry: e}))
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 38, orig: 180 * yen, rate: 0.2134, estimate: true},
		{account: "esun", amount: -38, orig: -180 * yen, rate: 0.2134, estimate: true},
	})
}
