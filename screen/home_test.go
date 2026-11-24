package screen_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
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
		"input":{"kind":"expense"},"postings":[{"subcategory_id":"lunch","amount":180000},{"payment_account_id":"cash","amount":-180000}]}`
	salaryTx = `{"id":"salary","kind":"income","date":"2026-11-05","item":"十一月薪資",
		"input":{"kind":"income"},"postings":[{"payment_account_id":"esun","amount":48000000},{"subcategory_id":"salary","amount":-48000000}]}`
	estimateTx = `{"id":"estimate","kind":"expense","date":"2026-11-11","item":"拉麵",
		"input":{"kind":"expense"},"postings":[{"subcategory_id":"lunch","amount":384000,"is_estimate":true},{"payment_account_id":"esun","amount":-384000,"is_estimate":true}]}`
	zeroCountTx = `{"id":"count","kind":"cash_count","date":"2026-11-11","item":"現金盤點",
		"input":{"kind":"cash_count","paymentAccountId":"cash","actualAmount":900000},"postings":[]}`
	exchangeBackTx = `{"id":"back","kind":"transfer","date":"2026-11-11","item":"換回台幣",
		"input":{"kind":"transfer","fromAccountId":"cash-jpy","toAccountId":"esun","amount":10000000,"toAmount":2800000},
		"postings":[{"payment_account_id":"esun","amount":2800000},{"payment_account_id":"cash-jpy","amount":-2900000},{"subcategory_id":"fx-gain-loss","amount":100000}]}`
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

func homeApp(t *testing.T, m syncer.Month) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	m.Settings = homeSettings()
	a.HomeRead("2026-11", m, nil)
	if !a.Home.Loaded {
		t.Fatalf("首頁沒有讀到：%s", a.Home.Error)
	}
	return a
}

func wantMoney(t *testing.T, what string, got screen.Money, want string) {
	t.Helper()
	if got.Text != want {
		t.Errorf("%s %q，要 %q", what, got.Text, want)
	}
}

func TestHomeShowsTheMonthTotalsWithSigns(t *testing.T) {
	a := homeApp(t, syncer.Month{Summary: []syncer.SummaryCell{cell("lunch", 180_000), cell("salary", -48_000_000)}})
	if got := screen.MonthLabel(a.Month); got != "2026 年 11 月" {
		t.Errorf("月份 %q", got)
	}
	h := a.Home.Content
	wantMoney(t, "月支出", h.Expense, "TWD -180")
	wantMoney(t, "月收入", h.Income, "TWD +48,000")
	wantMoney(t, "結餘", h.Balance, "TWD +47,820")
}

func TestExpenseAndIncomeHaveSigns(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx, salaryTx)})
	wantMoney(t, "支出", row(t, a, "鼎泰豐・小籠包").Amount, "TWD -180")
	wantMoney(t, "收入", row(t, a, "十一月薪資").Amount, "TWD +48,000")
}

func TestHomeGroupsTransactionsByTransactionDate(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx, estimateTx, salaryTx)})
	days := a.Home.Content.Days
	if len(days) != 2 || days[0].Label != "11/11 星期三" || days[1].Label != "11/5 星期四" {
		t.Fatalf("日期 %+v", days)
	}
	if days[0].Total == nil || days[0].Total.Text != "TWD -564" || len(days[0].Rows) != 2 {
		t.Errorf("11/11 的合計 %v、%d 筆", days[0].Total, len(days[0].Rows))
	}
}

func TestARowShowsMerchantAndItemOrOnlyItem(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx, salaryTx)})
	row(t, a, "鼎泰豐・小籠包")
	row(t, a, "十一月薪資")
}

func TestAnEstimateIsMarked(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, estimateTx)})
	if r := row(t, a, "拉麵"); r.Amount.Text != "TWD -384" || !r.Estimate {
		t.Errorf("估算的交易 %+v", r)
	}

	a = homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx)})
	if row(t, a, "鼎泰豐・小籠包").Estimate {
		t.Error("不是估算金額的交易是估算")
	}
}

func TestAnAmountWaitingForTheMarketRateShowsADash(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: exampleTransactions(t, "estimate-transactions-200.json")})
	wantMoney(t, "拉麵", row(t, a, "拉麵").Amount, screen.Unknown)
}

func TestACashCountWithNoDifferenceShowsDifferenceZero(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, zeroCountTx)})
	wantMoney(t, "現金盤點", row(t, a, "現金盤點").Amount, "差額 0")
}

func TestATransferShowsBothAccountsWithoutASign(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: exampleTransactions(t, "fx-transactions-200.json")})
	r := row(t, a, "換日圓")
	if r.Detail != "玉山 → 現金（JPY）" || r.Amount.Text != "TWD 14,500" || r.Received != "JPY 50,000" {
		t.Errorf("兌換 %+v", r)
	}
}

func TestAnExchangeBackShowsItsGainOrLoss(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, exchangeBackTx)})
	if r := row(t, a, "換回台幣"); r.Amount.Text != "JPY 10,000" || r.Received != "TWD 2,800" {
		t.Errorf("換回台幣 %+v", r)
	}
	wantMoney(t, "匯兌損益", row(t, a, "匯兌損益").Amount, "TWD -100")
}

func TestAMonthWithNoTransactionsSaysSo(t *testing.T) {
	a := homeApp(t, syncer.Month{})
	if len(a.Home.Content.Days) != 0 {
		t.Errorf("沒有交易的月份有 %+v", a.Home.Content.Days)
	}
}

func TestTheOpeningBalanceIsNotInTheList(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: exampleTransactions(t, "account-transactions-200.json")})
	if hasRow(a, "期初餘額") {
		t.Errorf("列表有期初餘額：%+v", allRows(a))
	}
	wantMoney(t, "現金盤點", row(t, a, "現金盤點").Amount, "TWD -100")
}

func TestSwitchingMonthsShowsThatMonthFromTheCache(t *testing.T) {
	srv := fakeworker.New(t)
	s := newSync(t, srv.URL)
	for _, month := range []string{"2026-10", "2026-11"} {
		if _, err := s.ReadMonth(t.Context(), month); err != nil {
			t.Fatal(err)
		}
	}
	srv.Close()

	a := newApp(screen.Preferences{})
	shows := func(label string, lunch bool) {
		t.Helper()
		showCached(a, s)
		if got := screen.MonthLabel(a.Month); got != label {
			t.Errorf("月份 %q，要 %q", got, label)
		}
		if a.Home.Loaded != lunch || hasRow(a, "午餐") != lunch {
			t.Errorf("%s：讀到 %v，有午餐 %v", label, a.Home.Loaded, hasRow(a, "午餐"))
		}
	}
	shows("2026 年 11 月", true)
	a.ShowMonth(screen.ShiftMonth(a.Month, -1))
	shows("2026 年 10 月", true)
	a.ShowMonth(screen.ShiftMonth(a.Month, -1))
	shows("2026 年 9 月", false)
	a.ShowMonth(screen.ShiftMonth(a.Month, 1))
	shows("2026 年 10 月", true)
}

func TestTheBalanceStaysHiddenAfterReopening(t *testing.T) {
	dir := t.TempDir()
	a := homeApp(t, syncer.Month{Summary: []syncer.SummaryCell{cell("lunch", 180_000), cell("salary", -48_000_000)}})
	a.ToggleBalance(saveTo(dir))
	if !a.Preferences.HideBalance {
		t.Error("隱藏後還顯示結餘")
	}

	reopened := screen.New(true, true, today, screen.LoadPreferences(dir))
	if !reopened.Preferences.HideBalance {
		t.Error("重開後顯示結餘")
	}
	reopened.ToggleBalance(saveTo(dir))
	if reopened.Preferences.HideBalance {
		t.Error("點顯示後還是隱藏")
	}
}

func TestAFailedReadKeepsTheCachedMonth(t *testing.T) {
	srv := fakeworker.New(t)
	s := newSync(t, srv.URL)
	if _, err := s.ReadMonth(t.Context(), "2026-11"); err != nil {
		t.Fatal(err)
	}
	srv.Close()

	a := newApp(screen.Preferences{})
	showCached(a, s)
	_, err := s.ReadMonth(t.Context(), "2026-11")
	a.HomeRead("2026-11", syncer.Month{}, err)
	if !a.Home.Loaded || !hasRow(a, "午餐") || a.Home.Error != "連不上伺服器" {
		t.Errorf("讀到 %v、有午餐 %v、錯誤 %q", a.Home.Loaded, hasRow(a, "午餐"), a.Home.Error)
	}
}

func TestAMonthReadThatEndsAfterSwitchingIsNotShown(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ShowMonth(screen.ShiftMonth(a.Month, -1))
	a.HomeRead("2026-11", syncer.Month{Settings: homeSettings(), Transactions: transactions(t, lunchTx)}, nil)
	if hasRow(a, "鼎泰豐・小籠包") {
		t.Error("10 月的畫面顯示 11 月的交易")
	}
}

func TestClearingTheCacheInSettingsLeavesNoCache(t *testing.T) {
	s := newSync(t, fakeworker.New(t).URL)
	if _, err := s.ReadMonth(t.Context(), "2026-11"); err != nil {
		t.Fatal(err)
	}
	a := newApp(screen.Preferences{})
	showCached(a, s)
	a.Open(screen.TabSettings)
	a.CacheCleared(s.ClearCache())
	if a.CacheMessage != "已清除快取" {
		t.Errorf("訊息 %q，錯誤 %q", a.CacheMessage, a.CacheError)
	}
	if _, ok := s.CachedMonth("2026-11"); ok {
		t.Error("還有快取")
	}
	a.Open(screen.TabHome)
	showCached(a, s)
	if hasRow(a, "午餐") {
		t.Error("首頁還顯示清除前的交易")
	}
}

func TestTheBalanceSettingThatCannotBeSavedShowsAnError(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ToggleBalance(saveTo(filepath.Join(t.TempDir(), "沒有這個資料夾")))
	if a.PreferencesError == "" {
		t.Error("設定沒有存下來，卻沒有錯誤")
	}
}

func TestReopeningInANewMonthShowsTheNewMonth(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.Reopen("2026-12-01")
	if got := screen.MonthLabel(a.Month); got != "2026 年 12 月" {
		t.Errorf("月份 %q", got)
	}
}

func TestReopeningKeepsAnEarlierMonthTheUserChose(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ShowMonth("2026-09")
	a.Reopen("2026-12-01")
	if got := screen.MonthLabel(a.Month); got != "2026 年 9 月" {
		t.Errorf("月份 %q", got)
	}
}

func TestARejectedMonthReadShowsLoginRequired(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.HomeRead("2026-11", syncer.Month{}, auth.ErrLoginRequired)
	if a.Phase != screen.PhaseRelogin {
		t.Errorf("階段 %v，要重新登入", a.Phase)
	}
}

func TestAMonthWithAnUnknownSubcategoryIsNotShownAsWrongTotals(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.HomeCached(syncer.Month{Settings: homeSettings(), Summary: []syncer.SummaryCell{cell("new", 180_000)}}, true)
	if a.Home.Loaded {
		t.Error("分類的快取比月彙總舊時，顯示了少算的金額")
	}
}

const refundTx = `{"id":"refund","kind":"expense","date":"2026-11-11","item":"小籠包退款",
	"input":{"kind":"expense","amount":-50000},"postings":[{"subcategory_id":"lunch","amount":-50000},{"payment_account_id":"cash","amount":50000}]}`

func TestTheDayTotalIncludesARefund(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, lunchTx, refundTx)})
	wantMoney(t, "退款", row(t, a, "小籠包退款").Amount, "TWD +50")
	if day := a.Home.Content.Days[0]; day.Total == nil || day.Total.Text != "TWD -130" {
		t.Errorf("11/11 的合計 %v，要 TWD -130", day.Total)
	}
}
