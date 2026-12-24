package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/screen"
)

func shown(text string) screen.Money { return screen.Money{Text: text} }

func totals() screen.Home {
	return screen.Home{Expense: shown("$-180"), Income: shown("$48,000"), Balance: shown("$47,820")}
}

func oneRow(r screen.HomeRow) screen.Home {
	r.Key = r.Title
	return screen.Home{Days: []screen.HomeDay{{Date: "2026-11-11", Label: "11/11 星期三", Rows: []screen.HomeRow{r}}}}
}

func TestHomeShowsTheMonthTotalsWithSigns(t *testing.T) {
	_, tt := homeShows(t, totals())
	wantTexts(t, tt, "2026 年 11 月", "月支出", "$-180", "月收入", "$48,000", "月結餘", "$47,820")
}

func TestAForeignRowShowsTheHomeAmountUnderTheAmount(t *testing.T) {
	_, tt := homeShows(t, oneRow(screen.HomeRow{Title: "拉麵", Amount: shown("¥-49,000"), HomeNote: "≈ NT$-10,000・估算"}))
	wantTexts(t, tt, "拉麵", "¥-49,000", "≈ NT$-10,000・估算")
}

func TestATransferShowsBothAccounts(t *testing.T) {
	_, tt := homeShows(t, oneRow(screen.HomeRow{Title: "換日圓", Detail: "玉山 → 現金（JPY）", Transfer: true, Amount: shown("¥50,000"), HomeNote: "≈ NT$14,500"}))
	wantTexts(t, tt, "換日圓", "玉山 → 現金（JPY）", "¥50,000", "≈ NT$14,500")
}

func drawnLeftOf(t *testing.T, tt *appTester, title string) bool {
	t.Helper()
	r, ok := tt.Find(title)
	if !ok {
		t.Fatalf("沒有 %q", title)
	}
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 402
	background := img.RGBAAt(1, int(r.Y*scale))
	for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
		for x := 1; x < int((r.X-2)*scale); x++ {
			if img.RGBAAt(x, y) != background {
				return true
			}
		}
	}
	return false
}

func TestEveryHomeRowHasAnIcon(t *testing.T) {
	day := screen.HomeDay{Date: "2026-11-11", Label: "11/11 星期三", Rows: []screen.HomeRow{
		{Key: "lunch", Title: "小籠包", Icon: "soup", Amount: shown("$-180")},
		{Key: "plain", Title: "沒有圖示和顏色", Amount: shown("$-50")},
		{Key: "exchange", Title: "換回台幣", Transfer: true, Amount: shown("¥10,000"), HomeNote: "≈ NT$2,800"},
		{Key: "fx", Title: "匯兌損益", Icon: "repeat", Amount: shown("$-100")},
	}}
	_, tt := homeShows(t, screen.Home{Days: []screen.HomeDay{day}})
	for _, r := range day.Rows {
		if !drawnLeftOf(t, tt, r.Title) {
			t.Errorf("%s 沒有圖示", r.Title)
		}
	}
}

func TestAMonthWithNoTransactionsSaysSo(t *testing.T) {
	a, tt := homeShows(t, screen.Home{})
	useSettings(a, entrySettings())
	a.state.HomeState.Home.Set(screen.Home{Ready: true})
	tt.Frame()
	wantTexts(t, tt, "這個月還沒有交易")
}

func TestALedgerWithoutPaymentAccountsOffersToAddOne(t *testing.T) {
	_, tt := homeShows(t, screen.Home{})
	wantTexts(t, tt, "帳本還是空的")
	click(t, tt, "新增付款帳戶")
	tt.Advance(settleTime)
	if _, ok := tt.Find("建立後不能改"); !ok {
		t.Errorf("按新增付款帳戶後沒有打開帳戶的新增頁：texts %q", tt.Texts())
	}
}

func openMonths(t *testing.T, tt *appTester) {
	t.Helper()
	click(t, tt, screen.MonthLabel(tt.app.state.HomeState.Month.Peek())+"，選擇月份")
}

func pickMonth(t *testing.T, tt *appTester, month string) {
	t.Helper()
	openMonths(t, tt)
	click(t, tt, month)
	tt.Advance(settleTime)
	tt.Frame()
}

func TestPickingAMonthShowsThatMonthFromTheCache(t *testing.T) {
	_, tt := homeShows(t, totals())
	pickMonth(t, tt, "10 月")
	tt.Advance(settleTime)
	wantTexts(t, tt, "2026 年 10 月", "載入中")
	noTexts(t, tt, "$-180")
	noButtons(t, tt, "選擇月份")
}

func TestTheMonthPanelTurnsToEarlierYearsButNotTheFuture(t *testing.T) {
	_, tt := homeShows(t, totals())
	openMonths(t, tt)
	if err := tt.Click("12 月"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月")
	click(t, tt, "前一年")
	click(t, tt, "12 月")
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2025 年 12 月")
	pickMonth(t, tt, "本月")
	wantTexts(t, tt, "2026 年 11 月")
}

func TestALongListLeavesTheTabsInReach(t *testing.T) {
	var rows []screen.HomeRow
	for range 40 {
		id := screen.NewID()
		rows = append(rows, screen.HomeRow{Key: id, TxID: id, Title: "小籠包", Amount: shown("$-180")})
	}
	_, tt := homeShows(t, screen.Home{Days: []screen.HomeDay{{Date: "2026-11-11", Label: "11/11 星期三", Rows: rows}}})
	click(t, tt, "設定")
}
