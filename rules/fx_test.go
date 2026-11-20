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

// fxNow 是換匯成本的測試的今天。
var fxNow = time.Date(2027, 12, 1, 9, 0, 0, 0, time.UTC)

// market 是幣別 → 交易日 → 市場匯率（rules.Rates.Market）。
type market = map[string]map[string]int64

// jpyOn 是只有日圓在 date 的市場匯率。
func jpyOn(date string, rate int64) market {
	return market{"JPY": {date: rate}}
}

// fxSettings 是測試的設定，加上系統子類別「匯兌損益」。
func fxSettings() rules.Settings {
	s := testSettings()
	s.Subcategories = append(s.Subcategories,
		rules.Subcategory{ID: "fx-gain-loss", CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true})
	return s
}

// fxLedger 是設定 fxSettings、還沒有交易、每個幣別和帳戶都完整的記憶體帳本。
func fxLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return ledgerOf(t, fxSettings())
}

// fxSend 在 l 上組裝 changes 並套用。今天是 fxNow，之後每送出一次晚 1 分鐘：先送出的交易建立時間比較早。
// rates 是呼叫方帶的市場匯率，可以是 nil。
func fxSend(t *testing.T, l rules.Ledger, rates market, changes ...rules.Change) (rules.Commit, rules.Ledger) {
	t.Helper()
	return sendInput(t, l, rules.AssembleInput{
		Changes: changes,
		Now:     fxNow.Add(time.Duration(l.Version()) * time.Minute),
		Rates:   rules.Rates{Market: rates},
		Actor:   "iphone",
	})
}

// exchangeIn 是用郵局的 twd 台幣換 orig（百分之一日圓）到現金（JPY）。
func exchangeIn(date string, twd, orig int64) rules.Transfer {
	return rules.Transfer{Date: date, Item: "換匯", FromAccountID: "post", ToAccountID: "cash-jpy", Amount: twd, ToAmount: orig}
}

func exchangeInto(id, date string, twd, orig int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: exchangeIn(date, twd, orig)}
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
	rate                 int64
	estimate             bool
}

// assertFxPostings 檢查記憶體帳本中交易 txID 的分錄，依順序比對；台幣分錄的 orig 和 rate 是 0。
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

// homeOf 是記憶體帳本中交易 txID 的子類別分錄的台幣金額。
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

// foreign-cash.test.ts「台幣金額 = 原幣金額 × 換匯成本，不標成估算」：14,500 台幣換 50,000 日圓，換匯成本 0.29。
func TestForeignExpenseIsValuedAtTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 14500, 50000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-04-02", 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 290, orig: 1000 * yen, rate: 29_000_000},
		{account: "cash-jpy", amount: -290, orig: -1000 * yen, rate: 29_000_000},
	})
}

// foreign-cash.test.ts「換兩次、匯率不同時，換匯成本是加權平均」：(14500 + 8100) ÷ 80000 × 1000 = 282.5。
func TestFxCostIsTheMovingWeightedAverage(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-02-02", 14500, 50000*yen),
		exchangeInto("ex2", "2027-02-03", 8100, 30000*yen),
	)
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-02-04", 1000*yen))
	if got := homeOf(t, l, "pay"); got != 283 {
		t.Errorf("台幣金額是 %d，要 283", got)
	}
}

// foreign-cash.test.ts「用交易日之前的換匯成本：之後才換的匯不影響」。
func TestFxCostAccumulatesByTransactionDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-05-01", 14500, 50000*yen),
		exchangeInto("ex2", "2027-05-10", 8100, 30000*yen),
	)
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-05-05", 1000*yen))
	if got := homeOf(t, l, "pay"); got != 290 {
		t.Errorf("台幣金額是 %d，要 290", got)
	}
}

// foreign-cash.test.ts「同一天依建立時間排序」：同一天先付的用 0.29，後換的匯之後再付的用 (14210 + 8100) ÷ 79000。
func TestFxCostOrdersTheSameDayByCreationTime(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-05-11", 14500, 50000*yen),
		rules.NewTransaction{TxID: "first", Entry: fxLunch("2027-05-12", "cash-jpy", 1000*yen), CreatedAt: fxNow.Add(-2 * time.Second)},
		rules.NewTransaction{TxID: "ex2", Entry: exchangeIn("2027-05-12", 8100, 30000*yen), CreatedAt: fxNow.Add(-time.Second)},
	)
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-05-12", 1000*yen))
	if got := homeOf(t, l, "first"); got != 290 {
		t.Errorf("先付的台幣金額是 %d，要 290", got)
	}
	if got := homeOf(t, l, "pay"); got != 282 {
		t.Errorf("台幣金額是 %d，要 282", got)
	}
}

// foreign-cash.test.ts「剛好用完時台幣成本也歸零，不留進位的零頭」：1,000 台幣換 3,333 日圓，分 3 次付 1,111 日圓。
func TestSpendingTheWholeBalanceUsesUpTheWholeCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-06", 1000, 3333*yen))
	_, l = fxSend(t, l, nil,
		payLunch("pay1", "2027-04-07", 1111*yen),
		payLunch("pay2", "2027-04-07", 1111*yen),
		payLunch("pay3", "2027-04-07", 1111*yen),
	)
	var sum int64
	for _, id := range []string{"pay1", "pay2", "pay3"} {
		sum += homeOf(t, l, id)
	}
	if sum != 1000 {
		t.Errorf("3 筆的台幣金額加起來是 %d，要 1000", sum)
	}
	if pool, _ := l.FxCost("JPY", "2027-04-07"); pool != (rules.FxPool{}) {
		t.Errorf("用完後的池是 %+v，要原幣餘額和台幣成本都是 0", pool)
	}
}

// foreign-cash.test.ts「沒有換匯紀錄時改用交易日的市場匯率，並標成估算」：1000 × 0.2134。
func TestForeignExpenseWithoutFxCostIsEstimatedAtTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-04-03", 21_340_000), payLunch("pay", "2027-04-03", 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 213, orig: 1000 * yen, rate: 21_300_000, estimate: true},
		{account: "cash-jpy", amount: -213, orig: -1000 * yen, rate: 21_300_000, estimate: true},
	})
}

// foreign-cash.test.ts「原幣餘額不夠時改用市場匯率，並標成估算」：只換了 1,000 日圓，付 2,000 日圓。
func TestForeignExpenseOverTheBalanceIsEstimatedAtTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-04", 290, 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-04-05", 21_340_000), payLunch("pay", "2027-04-05", 2000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 427, orig: 2000 * yen, rate: 21_350_000, estimate: true},
		{account: "cash-jpy", amount: -427, orig: -2000 * yen, rate: 21_350_000, estimate: true},
	})
}

// foreign-cash.test.ts「市場匯率抓不到時台幣金額先空著」：沒有那天的匯率時，台幣金額先記 0、匯率是 null，標成估算，由 FillEstimate 補算。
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

// 外幣交易：金額和幣別是原幣，台幣金額放在 homeAmount（和讀到的交易的快照相同）。
func TestNewForeignExpenseAuditRecordsTheHomeAmount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 14500, 50000*yen))
	commit, _ := fxSend(t, l, nil, payLunch("pay", "2027-04-02", 1000*yen))
	got := auditOf(t, commit, "pay")
	for field, want := range map[string]string{"amount": "100000", "currency": `"JPY"`, "homeAmount": "290"} {
		if got[field][1] != want {
			t.Errorf("%s 的新值是 %s，要 %s", field, got[field][1], want)
		}
	}
}
