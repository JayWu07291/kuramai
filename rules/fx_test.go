package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 外幣金額一律是百分之一單位：50,000 日圓是 5,000,000。
const yen = 100

// 換匯成本的測試都在 2027 年：舊 TS（foreign-cash.test.ts）的金額照搬，市場匯率固定 0.2134，
// 換匯成本都刻意和它不同，才分得出用的是哪一個。

// fxHistory 是帳戶、子類別齊全的帳本，2027 年每個月份都讀到了，txs 依交易日放進月份，
// 有記在外幣帳戶上的分錄時也放進那個幣別的外幣交易。
func fxHistory(txs ...rules.StoredTransaction) rules.History {
	h := ledgerHistory()
	h.Subcategories = append(h.Subcategories,
		rules.Subcategory{ID: "fx-gain-loss", CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true})
	for m := 1; m <= 12; m++ {
		h.MonthTransactions[time.Date(2027, time.Month(m), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")] = []rules.StoredTransaction{}
	}
	h.FxTransactions = map[string][]rules.StoredTransaction{"JPY": {}, "USD": {}}
	currency := map[string]string{}
	for _, a := range h.PaymentAccounts {
		currency[a.ID] = a.Currency
	}
	for _, tx := range txs {
		month := tx.Date[:7]
		h.MonthTransactions[month] = append(h.MonthTransactions[month], tx)
		seen := map[string]bool{}
		for _, p := range tx.Postings {
			if p.PaymentAccountID == nil {
				continue
			}
			if c := currency[*p.PaymentAccountID]; c != rules.HomeCurrency && !seen[c] {
				seen[c] = true
				h.FxTransactions[c] = append(h.FxTransactions[c], tx)
			}
		}
	}
	return h
}

// fxInput 是在 fxHistory(stored...) 上的修改。今天是 2027-12-01。
func fxInput(stored []rules.StoredTransaction, changes ...rules.Change) rules.CommitInput {
	return rules.CommitInput{
		Changes: changes,
		History: fxHistory(stored...),
		Now:     time.Date(2027, 12, 1, 9, 0, 0, 0, time.UTC),
		Rates:   rules.Rates{Market: map[string]map[string]float64{}},
		Actor:   "iphone",
	}
}

func createdOn(date string) string { return date + "T08:00:00Z" }

// storedExchangeIn 是讀到的一筆台幣換日圓：郵局付 twd 台幣，換到現金（JPY）orig（百分之一日圓）。
func storedExchangeIn(id, date string, twd, orig int64) rules.StoredTransaction {
	to, from, jpy, rate := "cash-jpy", "post", "JPY", float64(twd)/(float64(orig)/100)
	return rules.StoredTransaction{
		ID: id, Kind: "transfer", Date: date, Item: "換匯", Version: 1, CreatedAt: createdOn(date), UpdatedAt: createdOn(date),
		Postings: []rules.StoredPosting{
			{PaymentAccountID: &to, Amount: twd, OrigCurrency: &jpy, OrigAmount: &orig, FxRate: &rate},
			{PaymentAccountID: &from, Amount: -twd},
		},
	}
}

// storedFxLunch 是讀到的一筆用日圓帳戶付的午餐：午餐 +home、帳戶 −home，兩邊都記原幣和匯率。
func storedFxLunch(id, date, account string, home, orig int64, rate float64, estimate bool) rules.StoredTransaction {
	sub, jpy, out := "lunch", "JPY", -orig
	method := rules.MethodCash
	if account == "esun-jpy" {
		method = rules.MethodEPay
	}
	return rules.StoredTransaction{
		ID: id, Kind: "expense", Date: date, Item: "午餐", PaymentMethod: &method, Version: 1,
		CreatedAt: createdOn(date), UpdatedAt: createdOn(date),
		Postings: []rules.StoredPosting{
			{SubcategoryID: &sub, Amount: home, OrigCurrency: &jpy, OrigAmount: &orig, FxRate: &rate, IsEstimate: estimate},
			{PaymentAccountID: &account, Amount: -home, OrigCurrency: &jpy, OrigAmount: &out, FxRate: &rate, IsEstimate: estimate},
		},
	}
}

// fxLunch 是用日圓帳戶付 orig（百分之一日圓）的午餐。
func fxLunch(date, account string, orig int64) rules.Expense {
	return rules.Expense{Date: date, Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: account, Amount: orig, Currency: "JPY"}
}

func payLunch(id, date string, orig int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: fxLunch(date, "cash-jpy", orig)}
}

// fxPosting 是一筆外幣分錄要看的欄位。
type fxPosting struct {
	account, subcategory string
	amount, orig         int64
	rate                 float64
	estimate             bool
}

// assertFxPostings 檢查交易 txID 送出的分錄，依順序比對；台幣分錄的 orig 和 rate 是 0。
func assertFxPostings(t *testing.T, commit rules.Commit, txID string, want []fxPosting) {
	t.Helper()
	var got []fxPosting
	var sum int64
	for _, p := range commit.Rows.Postings {
		if p.TxID != txID {
			continue
		}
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

// homeOf 是交易 txID 送出的子類別分錄的台幣金額。
func homeOf(t *testing.T, commit rules.Commit, txID string) int64 {
	t.Helper()
	for _, p := range commit.Rows.Postings {
		if p.TxID == txID && p.SubcategoryID != nil {
			return p.Amount
		}
	}
	t.Fatalf("交易 %s 沒有送出子類別的分錄", txID)
	return 0
}

func assemble(t *testing.T, in rules.CommitInput) rules.Commit {
	t.Helper()
	commit, err := rules.AssembleCommit(in)
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

// foreign-cash.test.ts「台幣金額 = 原幣金額 × 換匯成本，不標成估算」：14,500 台幣換 50,000 日圓，換匯成本 0.29。
func TestForeignExpenseIsValuedAtTheFxCost(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex", "2027-04-01", 14500, 50000*yen)},
		payLunch("pay", "2027-04-02", 1000*yen),
	))
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 290, orig: 1000 * yen, rate: 0.29},
		{account: "cash-jpy", amount: -290, orig: -1000 * yen, rate: 0.29},
	})
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-04", subcategory: "lunch"}: 290,
		{month: "2027-04", account: "cash-jpy"}:  14500 - 290,
	})
}

// foreign-cash.test.ts「換兩次、匯率不同時，換匯成本是加權平均」：(14500 + 8100) ÷ 80000 × 1000 = 282.5。
func TestFxCostIsTheMovingWeightedAverage(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex1", "2027-02-02", 14500, 50000*yen),
			storedExchangeIn("ex2", "2027-02-03", 8100, 30000*yen),
		},
		payLunch("pay", "2027-02-04", 1000*yen),
	))
	if got := homeOf(t, commit, "pay"); got != 283 {
		t.Errorf("台幣金額是 %d，要 283", got)
	}
}

// foreign-cash.test.ts「用交易日之前的換匯成本：之後才換的匯不影響」。
func TestFxCostAccumulatesByTransactionDate(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex1", "2027-05-01", 14500, 50000*yen),
			storedExchangeIn("ex2", "2027-05-10", 8100, 30000*yen),
		},
		payLunch("pay", "2027-05-05", 1000*yen),
	))
	if got := homeOf(t, commit, "pay"); got != 290 {
		t.Errorf("台幣金額是 %d，要 290", got)
	}
}

// foreign-cash.test.ts「同一天依建立時間排序」：同一天先付的用 0.29，後換的匯之後再付的用 (14210 + 8100) ÷ 79000。
func TestFxCostOrdersTheSameDayByCreationTime(t *testing.T) {
	first := storedFxLunch("first", "2027-05-12", "cash-jpy", 290, 1000*yen, 0.29, false)
	first.CreatedAt = "2027-05-12T08:00:00Z"
	second := storedExchangeIn("ex2", "2027-05-12", 8100, 30000*yen)
	second.CreatedAt = "2027-05-12T09:00:00Z"
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex1", "2027-05-11", 14500, 50000*yen), first, second},
		payLunch("pay", "2027-05-12", 1000*yen),
	))
	if got := homeOf(t, commit, "pay"); got != 282 {
		t.Errorf("台幣金額是 %d，要 282", got)
	}
}

// foreign-cash.test.ts「剛好用完時台幣成本也歸零，不留進位的零頭」：1,000 台幣換 3,333 日圓，分 3 次付 1,111 日圓。
func TestSpendingTheWholeBalanceUsesUpTheWholeCost(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex", "2027-04-06", 1000, 3333*yen)},
		payLunch("pay1", "2027-04-07", 1111*yen),
		payLunch("pay2", "2027-04-07", 1111*yen),
		payLunch("pay3", "2027-04-07", 1111*yen),
	))
	var sum int64
	for _, id := range []string{"pay1", "pay2", "pay3"} {
		sum += homeOf(t, commit, id)
	}
	if sum != 1000 {
		t.Errorf("3 筆的台幣金額加起來是 %d，要 1000", sum)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-04", subcategory: "lunch"}: 1000,
		{month: "2027-04", account: "cash-jpy"}:  0,
	})
}

// foreign-cash.test.ts「沒有換匯紀錄時改用交易日的市場匯率，並標成估算」：1000 × 0.2134。
func TestForeignExpenseWithoutFxCostIsEstimatedAtTheMarketRate(t *testing.T) {
	in := fxInput(nil, payLunch("pay", "2027-04-03", 1000*yen))
	in.Rates.Market["JPY"] = map[string]float64{"2027-04-03": 0.2134}
	assertFxPostings(t, assemble(t, in), "pay", []fxPosting{
		{subcategory: "lunch", amount: 213, orig: 1000 * yen, rate: 0.2134, estimate: true},
		{account: "cash-jpy", amount: -213, orig: -1000 * yen, rate: 0.2134, estimate: true},
	})
}

// foreign-cash.test.ts「原幣餘額不夠時改用市場匯率，並標成估算」：只換了 1,000 日圓，付 2,000 日圓。
func TestForeignExpenseOverTheBalanceIsEstimatedAtTheMarketRate(t *testing.T) {
	in := fxInput([]rules.StoredTransaction{storedExchangeIn("ex", "2027-04-04", 290, 1000*yen)}, payLunch("pay", "2027-04-05", 2000*yen))
	in.Rates.Market["JPY"] = map[string]float64{"2027-04-05": 0.2134}
	assertFxPostings(t, assemble(t, in), "pay", []fxPosting{
		{subcategory: "lunch", amount: 427, orig: 2000 * yen, rate: 0.2134, estimate: true},
		{account: "cash-jpy", amount: -427, orig: -2000 * yen, rate: 0.2134, estimate: true},
	})
}

// foreign-cash.test.ts「市場匯率抓不到時台幣金額先空著」：沒有那天的匯率時，台幣金額先記 0、匯率是 null，標成估算，由 FillEstimate 補算。
func TestForeignExpenseWithoutAnyRateIsAPendingEstimate(t *testing.T) {
	commit := assemble(t, fxInput(nil, payLunch("pay", "2027-04-08", 1000*yen)))
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 0, orig: 1000 * yen, estimate: true},
		{account: "cash-jpy", amount: 0, orig: -1000 * yen, estimate: true},
	})
	for _, p := range commit.Rows.Postings {
		if p.FxRate != nil {
			t.Errorf("匯率是 %v，要 null", *p.FxRate)
		}
	}
}

// 外幣交易：金額和幣別是原幣，台幣金額放在 homeAmount（和讀到的交易的快照相同）。
func TestNewForeignExpenseAuditRecordsTheHomeAmount(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex", "2027-04-01", 14500, 50000*yen)},
		payLunch("pay", "2027-04-02", 1000*yen),
	))
	got := auditOf(t, commit, "pay")
	for field, want := range map[string]string{"amount": "100000", "currency": `"JPY"`, "homeAmount": "290"} {
		if got[field][1] != want {
			t.Errorf("%s 的新值是 %s，要 %s", field, got[field][1], want)
		}
	}
}

// 用到外幣帳戶時要讀到那個幣別的全部外幣交易，才算得出換匯成本。
func TestMissingFxTransactionsOfTheCurrencyIsAnError(t *testing.T) {
	in := fxInput(nil, payLunch("pay", "2027-04-02", 1000*yen))
	delete(in.History.FxTransactions, "JPY")
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("history 缺少日圓的外幣交易時要回傳錯誤")
	}
}
