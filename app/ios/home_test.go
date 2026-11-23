package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

func homeSettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true},
			{ID: "esun", Name: "玉山", Currency: "TWD"},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true},
		},
		Subcategories: []rules.Subcategory{
			{ID: "lunch", Kind: rules.KindExpense, Name: "午餐"},
			{ID: "salary", Kind: rules.KindIncome, Name: "薪資"},
			{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出"},
			{ID: rules.FxGainLossID, Kind: rules.KindExpense, Name: "匯兌損益"},
		},
		Merchants: []rules.Merchant{{ID: "dintaifung", Name: "鼎泰豐"}},
	}
}

func transactions(t *testing.T, jsons ...string) []rules.StoredTransaction {
	t.Helper()
	var out []rules.StoredTransaction
	for _, j := range jsons {
		var tx rules.StoredTransaction
		if err := json.Unmarshal([]byte(j), &tx); err != nil {
			t.Fatal(err)
		}
		out = append(out, tx)
	}
	return out
}

const (
	lunchTx = `{"id":"lunch","kind":"expense","date":"2026-11-11","item":"小籠包","merchant_id":"dintaifung",
		"input":{"kind":"expense"},"postings":[{"subcategory_id":"lunch","amount":180},{"payment_account_id":"cash","amount":-180}]}`
	salaryTx = `{"id":"salary","kind":"income","date":"2026-11-05","item":"十一月薪資",
		"input":{"kind":"income"},"postings":[{"payment_account_id":"esun","amount":48000},{"subcategory_id":"salary","amount":-48000}]}`
	estimateTx = `{"id":"estimate","kind":"expense","date":"2026-11-11","item":"拉麵",
		"input":{"kind":"expense"},"postings":[{"subcategory_id":"lunch","amount":384,"is_estimate":true},{"payment_account_id":"esun","amount":-384,"is_estimate":true}]}`
	zeroCountTx = `{"id":"count","kind":"cash_count","date":"2026-11-11","item":"現金盤點",
		"input":{"kind":"cash_count","paymentAccountId":"cash","actualAmount":900},"postings":[]}`
	exchangeBackTx = `{"id":"back","kind":"transfer","date":"2026-11-11","item":"換回台幣",
		"input":{"kind":"transfer","fromAccountId":"cash-jpy","toAccountId":"esun","amount":1000000,"toAmount":2800},
		"postings":[{"payment_account_id":"esun","amount":2800},{"payment_account_id":"cash-jpy","amount":-2900},{"subcategory_id":"fx-gain-loss","amount":100}]}`
)

func exampleTransactions(t *testing.T, name string) []rules.StoredTransaction {
	t.Helper()
	var body struct {
		Transactions []rules.StoredTransaction `json:"transactions"`
	}
	fakeworker.ReadExample(t, name, &body)
	return body.Transactions
}

func cell(subcategory string, amount int64) syncer.SummaryCell {
	return syncer.SummaryCell{SubcategoryID: &subcategory, Amount: amount}
}

func homeApp(t *testing.T, m syncer.Month) *app {
	t.Helper()
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	m.Settings = homeSettings()
	a.state.HomeRead("2026-11", m, nil)
	return a
}

func homeTester(t *testing.T, a *app) *ui.Tester {
	t.Helper()
	return ui.NewTester(a.view, 402, 874)
}

func wantTexts(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	for _, w := range want {
		if !tt.HasText(w) {
			t.Errorf("沒有 %q：texts %q", w, tt.Texts())
		}
	}
}

func TestHomeShowsTheMonthTotalsWithSigns(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Summary: []syncer.SummaryCell{cell("lunch", 180), cell("salary", -48000)}}))
	wantTexts(t, tt, "2026 年 11 月", "月支出", "TWD -180", "月收入", "TWD +48,000", "結餘", "TWD +47,820")
}

func TestExpenseAndIncomeHaveSigns(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx, salaryTx)}))
	wantTexts(t, tt, "TWD -180", "TWD +48,000")
}

func TestHomeGroupsTransactionsByTransactionDate(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx, estimateTx, salaryTx)}))
	wantTexts(t, tt, "11/11 星期三", "TWD -564", "11/5 星期四")
}

func TestARowShowsMerchantAndItemOrOnlyItem(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx, salaryTx)}))
	wantTexts(t, tt, "鼎泰豐・小籠包", "十一月薪資")
}

func TestAnEstimateIsMarked(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: transactions(t, estimateTx)}))
	wantTexts(t, tt, "拉麵", "TWD -384", "估算")

	tt = homeTester(t, homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx)}))
	if tt.HasText("估算") {
		t.Error("不是估算金額的交易有「估算」")
	}
}

func TestAnAmountWaitingForTheMarketRateShowsADash(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: exampleTransactions(t, "estimate-transactions-200.json")}))
	wantTexts(t, tt, "拉麵", "—")
}

func TestACashCountWithNoDifferenceShowsDifferenceZero(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: transactions(t, zeroCountTx)}))
	wantTexts(t, tt, "現金盤點", "差額 0")
}

func TestATransferShowsBothAccountsWithoutASign(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: exampleTransactions(t, "fx-transactions-200.json")}))
	wantTexts(t, tt, "換日圓", "玉山 → 現金（JPY）", "TWD 14,500", "JPY 50,000")
}

func TestAnExchangeBackShowsItsGainOrLoss(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: transactions(t, exchangeBackTx)}))
	wantTexts(t, tt, "換回台幣", "JPY 10,000", "TWD 2,800", "匯兌損益", "TWD -100")
}

func TestAMonthWithNoTransactionsSaysSo(t *testing.T) {
	wantTexts(t, homeTester(t, homeApp(t, syncer.Month{})), "這個月還沒有交易")
}

func TestTheOpeningBalanceIsNotInTheList(t *testing.T) {
	tt := homeTester(t, homeApp(t, syncer.Month{Transactions: exampleTransactions(t, "account-transactions-200.json")}))
	if tt.HasText("期初餘額") {
		t.Errorf("texts %q", tt.Texts())
	}
	wantTexts(t, tt, "現金盤點", "TWD -100")
}

func TestSwitchingMonthsShowsThatMonthFromTheCache(t *testing.T) {
	srv := fakeworker.New(t)
	a := newApp(t, srv.URL, t.TempDir(), t.TempDir())
	for _, month := range []string{"2026-10", "2026-11"} {
		if _, err := a.sync.ReadMonth(t.Context(), month); err != nil {
			t.Fatal(err)
		}
	}
	srv.Close()

	tt := homeTester(t, a)
	wantTexts(t, tt, "2026 年 11 月", "午餐")
	click(t, tt, "上個月")
	wantTexts(t, tt, "2026 年 10 月", "午餐")
	click(t, tt, "上個月")
	wantTexts(t, tt, "2026 年 9 月", "—")
	if tt.HasText("午餐") {
		t.Errorf("沒讀過的月份顯示別的月份的交易：texts %q", tt.Texts())
	}
	click(t, tt, "下個月")
	wantTexts(t, tt, "2026 年 10 月", "午餐")
}

func click(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
}

func TestTheBalanceStaysHiddenAfterReopening(t *testing.T) {
	m := syncer.Month{Settings: homeSettings(), Summary: []syncer.SummaryCell{cell("lunch", 180), cell("salary", -48000)}}
	a := homeApp(t, m)
	tt := homeTester(t, a)
	click(t, tt, "隱藏結餘")
	if tt.HasText("TWD +47,820") {
		t.Error("隱藏後還顯示結餘")
	}
	wantTexts(t, tt, "TWD -180", "TWD +48,000")

	reopened := newApp(t, "http://127.0.0.1:1", t.TempDir(), a.dataDir)
	reopened.state.HomeRead("2026-11", m, nil)
	tt = homeTester(t, reopened)
	if tt.HasText("TWD +47,820") {
		t.Error("重開後顯示結餘")
	}
	click(t, tt, "顯示結餘")
	wantTexts(t, tt, "TWD +47,820")
}

func TestAFailedReadKeepsTheCachedMonth(t *testing.T) {
	srv := fakeworker.New(t)
	a := newApp(t, srv.URL, t.TempDir(), t.TempDir())
	if _, err := a.sync.ReadMonth(t.Context(), "2026-11"); err != nil {
		t.Fatal(err)
	}
	srv.Close()

	tt := homeTester(t, a)
	_, err := a.sync.ReadMonth(t.Context(), "2026-11")
	a.state.HomeRead("2026-11", syncer.Month{}, err)
	tt.Frame()
	wantTexts(t, tt, "午餐", "讀取失敗：連不上伺服器。現在顯示上次讀取的內容。")
}

func TestAMonthReadThatEndsAfterSwitchingIsNotShown(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	tt := homeTester(t, a)
	click(t, tt, "上個月")
	a.state.HomeRead("2026-11", syncer.Month{Settings: homeSettings(), Transactions: transactions(t, lunchTx)}, nil)
	tt.Frame()
	if tt.HasText("鼎泰豐・小籠包") {
		t.Error("10 月的畫面顯示 11 月的交易")
	}
}

func TestClearingTheCacheInSettingsLeavesNoCache(t *testing.T) {
	a := newApp(t, fakeworker.New(t).URL, t.TempDir(), t.TempDir())
	if _, err := a.sync.ReadMonth(t.Context(), "2026-11"); err != nil {
		t.Fatal(err)
	}
	tt := homeTester(t, a)
	click(t, tt, "設定")
	click(t, tt, "清除快取")
	wantTexts(t, tt, "已清除快取")
	if _, ok := a.sync.CachedMonth("2026-11"); ok {
		t.Error("還有快取")
	}
	click(t, tt, "首頁")
	if tt.HasText("午餐") {
		t.Error("首頁還顯示清除前的交易")
	}
}

type memSecrets map[string][]byte

func (m memSecrets) Get(key string) ([]byte, error) {
	if b, ok := m[key]; ok {
		return b, nil
	}
	return nil, auth.ErrNoSecret
}

func (m memSecrets) Set(key string, v []byte) error { m[key] = v; return nil }

func (m memSecrets) Delete(key string) error { delete(m, key); return nil }

func TestLoggingOutDeletesTheCache(t *testing.T) {
	a := newApp(t, fakeworker.New(t).URL, t.TempDir(), t.TempDir())
	a.auth = auth.New(auth.Config{Secrets: memSecrets{}})
	if _, err := a.sync.ReadMonth(t.Context(), "2026-11"); err != nil {
		t.Fatal(err)
	}
	if err := a.endLogin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.sync.CachedMonth("2026-11"); ok {
		t.Error("登出後還有快取")
	}
}

func TestTheBalanceSettingThatCannotBeSavedShowsAnError(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), filepath.Join(t.TempDir(), "沒有這個資料夾"))
	tt := homeTester(t, a)
	click(t, tt, "隱藏結餘")
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "設定沒有存下來：") }) {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestReopeningInANewMonthShowsTheNewMonth(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.Reopen("2026-12-01")
	wantTexts(t, homeTester(t, a), "2026 年 12 月")
}

func TestReopeningKeepsAnEarlierMonthTheUserChose(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.ShowMonth("2026-09")
	a.state.Reopen("2026-12-01")
	wantTexts(t, homeTester(t, a), "2026 年 9 月")
}

func TestARejectedMonthReadShowsLoginRequired(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.HomeRead("2026-11", syncer.Month{}, auth.ErrLoginRequired)
	wantTexts(t, homeTester(t, a), "需要重新登入")
}

func TestAMonthWithAnUnknownSubcategoryIsNotShownAsWrongTotals(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.HomeCached(syncer.Month{Settings: homeSettings(), Summary: []syncer.SummaryCell{cell("new", 180)}}, true)
	if a.state.Home.Loaded {
		t.Error("分類的快取比月彙總舊時，顯示了少算的金額")
	}
}

func TestALongListLeavesTheTabsInReach(t *testing.T) {
	var many []rules.StoredTransaction
	for range 40 {
		tx := transactions(t, lunchTx)[0]
		tx.ID = syncer.NewID()
		many = append(many, tx)
	}
	click(t, homeTester(t, homeApp(t, syncer.Month{Transactions: many})), "設定")
}
