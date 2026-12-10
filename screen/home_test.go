package screen_test

import (
	"path/filepath"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func homeSettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash},
			{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD"},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", Kind: rules.AccountCash},
		},
		Subcategories: []rules.Subcategory{
			{ID: "lunch", Kind: rules.KindExpense, Name: "午餐"},
			{ID: "salary", Kind: rules.KindIncome, Name: "薪資"},
			{ID: rules.UnrecordedExpenseID, Kind: rules.KindExpense, Name: "未記錄的現金支出"},
			{ID: rules.FxGainLossID, Kind: rules.KindExpense, Name: "匯兌損益"},
		},
		Merchants: []rules.Merchant{{ID: "dintaifung", Name: "鼎泰豐"}},
	}
}

func monthOf(rows ...rules.TransactionRow) view.HomeMonthData {
	m := view.HomeMonthData{Month: "2026-11"}
	for _, r := range rows {
		if r.Kind == rules.KindOpeningBalance {
			continue
		}
		if n := len(m.Days); n == 0 || m.Days[n-1].Date != r.Date {
			m.Days = append(m.Days, view.DayGroup{Date: r.Date})
		}
		d := &m.Days[len(m.Days)-1]
		d.Transactions = append(d.Transactions, view.TransactionView{Row: r})
		if r.SubcategoryID != nil {
			d.NetAmount += rules.Signed(r.Kind, r.SubcatAmount)
		}
	}
	return m
}

func monthTotals(expense, income int64) view.HomeMonthData {
	return view.HomeMonthData{Month: "2026-11", Expense: expense, Income: income, Net: income - expense}
}

var (
	lunchTx = rules.TransactionRow{ID: "lunch", Kind: rules.KindExpense, Date: "2026-11-11", Item: "小籠包", MerchantID: ptr("dintaifung"),
		SubcategoryID: ptr("lunch"), AccountID: "cash", PaymentMethod: ptr(rules.MethodCash), OrigCurrency: "TWD", OrigAmount: 180_000, AccountDelta: -180_000, SubcatAmount: 180_000}
	salaryTx = rules.TransactionRow{ID: "salary", Kind: rules.KindIncome, Date: "2026-11-05", Item: "十一月薪資",
		SubcategoryID: ptr("salary"), AccountID: "esun", OrigCurrency: "TWD", OrigAmount: 48_000_000, AccountDelta: 48_000_000, SubcatAmount: 48_000_000}
	estimateTx = rules.TransactionRow{ID: "estimate", Kind: rules.KindExpense, Date: "2026-11-11", Item: "拉麵", SubcategoryID: ptr("lunch"), AccountID: "esun",
		PaymentMethod: ptr(rules.MethodCard), OrigCurrency: "JPY", OrigAmount: 1_800_000, AccountDelta: -384_000, SubcatAmount: 384_000, IsEstimate: true, MarketRate: ptr(rules.Rate(0.2133))}
	zeroCountTx = rules.TransactionRow{ID: "count", Kind: rules.KindCashCount, Date: "2026-11-11", Item: "盤點", AccountID: "cash", OrigCurrency: "TWD", ActualAmount: ptr(int64(900_000))}
	exchangeTx  = rules.TransactionRow{ID: "exchange", Kind: rules.KindTransfer, Date: "2026-11-11", Item: "換日圓", SubcategoryID: ptr(rules.FxGainLossID),
		AccountID: "esun", ToAccountID: ptr("cash-jpy"), OrigCurrency: "TWD", OrigAmount: 14_500_000, ToOrigCurrency: ptr("JPY"), ToOrigAmount: ptr(int64(50_000_000)),
		AccountDelta: -14_500_000, ToAccountDelta: ptr(int64(50_000_000)), MarketRate: ptr(rules.Rate(0.29))}
	exchangeBackTx = rules.TransactionRow{ID: "back", Kind: rules.KindTransfer, Date: "2026-11-11", Item: "換回台幣", SubcategoryID: ptr(rules.FxGainLossID),
		AccountID: "cash-jpy", ToAccountID: ptr("esun"), OrigCurrency: "JPY", OrigAmount: 10_000_000, ToOrigCurrency: ptr("TWD"), ToOrigAmount: ptr(int64(2_800_000)),
		AccountDelta: -10_000_000, ToAccountDelta: ptr(int64(2_800_000)), SubcatAmount: 100_000, MarketRate: ptr(rules.Rate(0.29))}
	openingTx = rules.TransactionRow{ID: "opening-balance-cash", Kind: rules.KindOpeningBalance, Date: "2026-11-01", Item: "期初餘額", AccountID: "cash",
		OrigCurrency: "TWD", OrigAmount: 1_000_000, AccountDelta: 1_000_000}
	shortfallCountTx = rules.TransactionRow{ID: "count-short", Kind: rules.KindCashCount, Date: "2026-11-11", Item: "盤點", SubcategoryID: ptr(rules.UnrecordedExpenseID),
		AccountID: "cash", OrigCurrency: "TWD", OrigAmount: 100_000, AccountDelta: -100_000, SubcatAmount: 100_000, ActualAmount: ptr(int64(900_000))}
	pendingTx = rules.TransactionRow{ID: "pending", Kind: rules.KindExpense, Date: "2026-11-11", Item: "拉麵", SubcategoryID: ptr("lunch"), AccountID: "esun",
		PaymentMethod: ptr(rules.MethodCard), OrigCurrency: "JPY", OrigAmount: 1_800_000, IsEstimate: true, PendingFill: true}
)

func homeApp(t *testing.T, m view.HomeMonthData) *screen.App {
	t.Helper()
	return homeAppWith(t, homeSettings(), m)
}

func homeAppWith(t *testing.T, s rules.Settings, m view.HomeMonthData) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	useSettings(a, s)
	a.SetHomeMonth(m)
	if !a.Home.Ready {
		t.Fatalf("首頁沒有顯示：%s", a.Home.Error)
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
	a := homeApp(t, monthTotals(180_000, 48_000_000))
	if got := screen.MonthLabel(a.Month); got != "2026 年 11 月" {
		t.Errorf("月份 %q", got)
	}
	h := a.Home
	wantMoney(t, "月支出", h.Expense, "$-180")
	wantMoney(t, "月收入", h.Income, "$48,000")
	wantMoney(t, "結餘", h.Balance, "$47,820")
}

func TestHomeGroupsTransactionsByTransactionDate(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx, estimateTx, salaryTx))
	days := a.Home.Days
	if len(days) != 2 || days[0].Label != "11/11 星期三" || days[1].Label != "11/5 星期四" {
		t.Fatalf("日期 %+v", days)
	}
	if days[0].Total == nil || days[0].Total.Text != "$-564" || len(days[0].Rows) != 2 {
		t.Errorf("11/11 的合計 %v、%d 筆", days[0].Total, len(days[0].Rows))
	}
}

func TestARowShowsMerchantAndItemOrOnlyItem(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx, salaryTx))
	row(t, a, "鼎泰豐・小籠包")
	row(t, a, "十一月薪資")
}

func TestACashCountWithNoDifferenceShowsDifferenceZero(t *testing.T) {
	a := homeApp(t, monthOf(zeroCountTx))
	wantMoney(t, "盤點", row(t, a, "盤點").Amount, "差額 0")
	if r := row(t, a, "盤點"); r.Icon != "" || r.Transfer {
		t.Errorf("差額 0 的現金盤點有圖示 %+v", r)
	}
}

func TestATransferShowsBothAccounts(t *testing.T) {
	a := homeApp(t, monthOf(exchangeTx))
	if r := row(t, a, "換日圓"); r.Detail != "玉山 → 現金（JPY）" || !r.Transfer {
		t.Errorf("兌換 %+v", r)
	}
}

func TestAnExchangeBackShowsItsGainOrLoss(t *testing.T) {
	a := homeApp(t, monthOf(exchangeBackTx))
	wantRow(t, a, "換回台幣", "¥10,000", "≈ NT$2,800")
	wantRow(t, a, "匯兌損益", "$-100", "")
}

func TestAMonthWithNoTransactionsSaysSo(t *testing.T) {
	a := homeApp(t, monthOf())
	if len(a.Home.Days) != 0 {
		t.Errorf("沒有交易的月份有 %+v", a.Home.Days)
	}
}

func TestTheOpeningBalanceIsNotInTheList(t *testing.T) {
	a := homeApp(t, monthOf(openingTx, shortfallCountTx))
	if hasRow(a, "期初餘額") {
		t.Errorf("列表有期初餘額：%+v", allRows(a))
	}
	wantMoney(t, "盤點", row(t, a, "盤點").Amount, "$-100")
}

func TestTheBalanceStaysHiddenAfterReopening(t *testing.T) {
	dir := t.TempDir()
	a := homeApp(t, monthTotals(180_000, 48_000_000))
	a.ToggleBalance(saveTo(dir))
	if !a.Preferences.HideBalance {
		t.Error("隱藏後還顯示結餘")
	}

	reopened := screen.New(true, today, screen.LoadPreferences(dir), screen.DefaultThemeStore())
	if !reopened.Preferences.HideBalance {
		t.Error("重開後顯示結餘")
	}
	reopened.ToggleBalance(saveTo(dir))
	if reopened.Preferences.HideBalance {
		t.Error("點顯示後還是隱藏")
	}
}

func TestAMonthReadThatEndsAfterSwitchingIsNotShown(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ShowMonth(screen.ShiftMonth(a.Month, -1))
	useSettings(a, homeSettings())
	a.SetHomeMonth(monthOf(lunchTx))
	if hasRow(a, "鼎泰豐・小籠包") {
		t.Error("10 月的畫面顯示 11 月的交易")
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

func TestAMonthWithAnUnknownSubcategoryIsNotShownAsWrongTotals(t *testing.T) {
	a := newApp(screen.Preferences{})
	useSettings(a, homeSettings())
	a.SetHomeMonth(view.HomeMonthData{Month: "2026-11", Expense: 180_000, MissingSub: true})
	if a.Home.Ready || a.Home.Error == "" {
		t.Errorf("分類缺少子類別時，首頁是 %+v，要不顯示金額並說明原因", a.Home)
	}
}

var refundTx = rules.TransactionRow{ID: "refund", Kind: rules.KindExpense, Date: "2026-11-11", Item: "小籠包退款", SubcategoryID: ptr("lunch"), AccountID: "cash",
	PaymentMethod: ptr(rules.MethodCash), OrigCurrency: "TWD", OrigAmount: -50_000, AccountDelta: 50_000, SubcatAmount: -50_000}

func TestTheDayTotalIncludesARefund(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx, refundTx))
	if day := a.Home.Days[0]; day.Total == nil || day.Total.Text != "$-130" {
		t.Errorf("11/11 的合計 %v，要 $-130", day.Total)
	}
}

func wantRow(t *testing.T, a *screen.App, title, amount, home string) {
	t.Helper()
	r := row(t, a, title)
	if r.Amount.Text != amount || r.HomeNote != home || r.Amount.Tone != screen.ToneNone {
		t.Errorf("%s：金額 %q（%v）、小字 %q，要 %q、%q、中性色", title, r.Amount.Text, r.Amount.Tone, r.HomeNote, amount, home)
	}
}

var (
	foreignExpenseTx = rules.TransactionRow{ID: "ramen", Kind: rules.KindExpense, Date: "2026-11-11", Item: "拉麵", SubcategoryID: ptr("lunch"), AccountID: "cash-jpy",
		PaymentMethod: ptr(rules.MethodCash), OrigCurrency: "JPY", OrigAmount: 49_000_000, AccountDelta: -49_000_000, SubcatAmount: 10_000_000, MarketRate: ptr(rules.Rate(0.204))}
	foreignEstimateTx = rules.TransactionRow{ID: "sushi", Kind: rules.KindExpense, Date: "2026-11-11", Item: "壽司", SubcategoryID: ptr("lunch"), AccountID: "esun",
		PaymentMethod: ptr(rules.MethodCard), OrigCurrency: "JPY", OrigAmount: 49_000_000, AccountDelta: -10_000_000, SubcatAmount: 10_000_000, IsEstimate: true, MarketRate: ptr(rules.Rate(0.204))}
	decimalTx = rules.TransactionRow{ID: "coffee", Kind: rules.KindExpense, Date: "2026-11-11", Item: "咖啡", SubcategoryID: ptr("lunch"), AccountID: "esun",
		PaymentMethod: ptr(rules.MethodCard), OrigCurrency: "USD", OrigAmount: 3_250, AccountDelta: -95_250, SubcatAmount: 95_250, IsEstimate: true, MarketRate: ptr(rules.Rate(29.3))}
	zeroRefundTx = rules.TransactionRow{ID: "refund-all", Kind: rules.KindExpense, Date: "2026-11-11", Item: "全額退款", SubcategoryID: ptr("lunch"), AccountID: "cash",
		PaymentMethod: ptr(rules.MethodCash), OrigCurrency: "TWD", OrigAmount: -180_000, AccountDelta: 180_000, SubcatAmount: -180_000}
)

func TestEachHomeRowShowsTheInputAmountTimesItsMultiplier(t *testing.T) {
	cases := map[string]struct {
		tx                  rules.TransactionRow
		title, amount, home string
	}{
		"支出":   {tx: lunchTx, title: "鼎泰豐・小籠包", amount: "$-180"},
		"收入":   {tx: salaryTx, title: "十一月薪資", amount: "$48,000"},
		"轉帳":   {tx: exchangeTx, title: "換日圓", amount: "¥50,000", home: "≈ NT$14,500"},
		"退款":   {tx: refundTx, title: "小籠包退款", amount: "$50"},
		"外幣支出": {tx: foreignExpenseTx, title: "拉麵", amount: "¥-49,000", home: "≈ NT$-10,000"},
		"兌換":   {tx: exchangeBackTx, title: "換回台幣", amount: "¥10,000", home: "≈ NT$2,800"},
		"估算":   {tx: foreignEstimateTx, title: "壽司", amount: "¥-49,000", home: "≈ NT$-10,000・估算"},
		"待補算":  {tx: pendingTx, title: "拉麵", amount: "¥-1,800", home: "≈ NT$—"},
		"有小數":  {tx: decimalTx, title: "咖啡", amount: "US$-3.25", home: "≈ NT$-95.25・估算"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			wantRow(t, homeApp(t, monthOf(c.tx)), c.title, c.amount, c.home)
		})
	}
}

func TestTheDayTotalIsColouredBySign(t *testing.T) {
	cases := map[string]struct {
		txs  []rules.TransactionRow
		text string
		tone screen.Tone
	}{
		"負數": {txs: []rules.TransactionRow{lunchTx}, text: "$-180", tone: screen.ToneExpense},
		"正數": {txs: []rules.TransactionRow{refundTx}, text: "$50", tone: screen.ToneIncome},
		"0":  {txs: []rules.TransactionRow{lunchTx, zeroRefundTx}, text: "$0", tone: screen.ToneNone},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			a := homeApp(t, monthOf(c.txs...))
			if d := a.Home.Days[0]; d.Total == nil || d.Total.Text != c.text || d.Total.Tone != c.tone {
				t.Errorf("單日總數 %+v，要 %q、%v", d.Total, c.text, c.tone)
			}
		})
	}
}

func TestARowShowsItsSubcategoryIconAndColour(t *testing.T) {
	s := homeSettings()
	s.Subcategories[0].Icon, s.Subcategories[0].Swatch = "soup", 3
	s.Subcategories[3].Icon, s.Subcategories[3].Swatch = "repeat", 10
	a := homeAppWith(t, s, monthOf(lunchTx, exchangeBackTx))
	if r := row(t, a, "鼎泰豐・小籠包"); r.Icon != "soup" || r.Swatch != 3 || r.Transfer {
		t.Errorf("午餐 %+v", r)
	}
	if r := row(t, a, "匯兌損益"); r.Icon != "repeat" || r.Swatch != 10 {
		t.Errorf("匯兌損益 %+v", r)
	}
	if r := row(t, a, "換回台幣"); !r.Transfer {
		t.Errorf("兌換 %+v", r)
	}
}

var movedJPYTx = rules.TransactionRow{ID: "moved", Kind: rules.KindTransfer, Date: "2026-11-11", Item: "存日圓", AccountID: "cash-jpy", ToAccountID: ptr("bank-jpy"),
	OrigCurrency: "JPY", OrigAmount: 20_000_000, AccountDelta: -20_000_000, ToAccountDelta: ptr(int64(20_000_000))}

func TestATransferBetweenForeignAccountsShowsTheAmountMoved(t *testing.T) {
	s := homeSettings()
	s.PaymentAccounts = append(s.PaymentAccounts, rules.PaymentAccount{ID: "bank-jpy", Name: "銀行（JPY）", Kind: rules.AccountBank, Currency: "JPY"})
	a := homeAppWith(t, s, monthOf(movedJPYTx))
	wantRow(t, a, "存日圓", "¥20,000", "")
}

func TestTheMonthMovesAcrossYears(t *testing.T) {
	for _, c := range []struct {
		from  string
		delta int
		want  string
	}{
		{"2026-01", -1, "2025-12"},
		{"2026-12", 1, "2027-01"},
	} {
		if got := screen.ShiftMonth(c.from, c.delta); got != c.want {
			t.Errorf("%s 移動 %d 個月是 %s，要 %s", c.from, c.delta, got, c.want)
		}
	}
}
