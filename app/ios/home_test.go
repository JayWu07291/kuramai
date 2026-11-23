package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func shown(text string) screen.Money { return screen.Money{Text: text} }

func totals() screen.Home {
	return screen.Home{Expense: shown("TWD -180"), Income: shown("TWD +48,000"), Balance: shown("TWD +47,820")}
}

func oneRow(r screen.HomeRow) screen.Home {
	r.Key = r.Title
	return screen.Home{Days: []screen.HomeDay{{Date: "2026-11-11", Label: "11/11 星期三", Rows: []screen.HomeRow{r}}}}
}

func TestHomeShowsTheMonthTotalsWithSigns(t *testing.T) {
	_, tt := homeShows(t, totals())
	wantTexts(t, tt, "2026 年 11 月", "月支出", "TWD -180", "月收入", "TWD +48,000", "結餘", "TWD +47,820")
}

func TestAnEstimateIsMarked(t *testing.T) {
	_, tt := homeShows(t, oneRow(screen.HomeRow{Title: "拉麵", Amount: shown("TWD -384"), Estimate: true}))
	wantTexts(t, tt, "拉麵", "TWD -384", "估算")

	_, tt = homeShows(t, oneRow(screen.HomeRow{Title: "小籠包", Amount: shown("TWD -180")}))
	noTexts(t, tt, "估算")
}

func TestATransferShowsBothAccountsWithoutASign(t *testing.T) {
	_, tt := homeShows(t, oneRow(screen.HomeRow{Title: "換日圓", Detail: "玉山 → 現金（JPY）", Amount: shown("TWD 14,500"), Received: "JPY 50,000"}))
	wantTexts(t, tt, "換日圓", "玉山 → 現金（JPY）", "TWD 14,500", "JPY 50,000")
}

func TestAMonthWithNoTransactionsSaysSo(t *testing.T) {
	_, tt := homeShows(t, screen.Home{})
	wantTexts(t, tt, "這個月還沒有交易")
}

func TestSwitchingMonthsShowsThatMonthFromTheCache(t *testing.T) {
	_, tt := homeShows(t, totals())
	click(t, tt, "上個月")
	wantTexts(t, tt, "2026 年 10 月", "—")
	noTexts(t, tt, "TWD -180")
	click(t, tt, "下個月")
	wantTexts(t, tt, "2026 年 11 月")
}

func TestTheBalanceStaysHiddenAfterReopening(t *testing.T) {
	_, tt := homeShows(t, totals())
	click(t, tt, "隱藏結餘")
	noTexts(t, tt, "TWD +47,820")
	wantTexts(t, tt, "TWD -180", "TWD +48,000")
	click(t, tt, "顯示結餘")
	wantTexts(t, tt, "TWD +47,820")
}

func TestAFailedReadKeepsTheCachedMonth(t *testing.T) {
	a, tt := homeShows(t, oneRow(screen.HomeRow{Title: "午餐", Amount: shown("TWD -180")}))
	a.state.Home.Error = "連不上伺服器"
	tt.Frame()
	wantTexts(t, tt, "午餐", "讀取失敗：連不上伺服器。現在顯示上次讀取的內容。")
}

func TestClearingTheCacheInSettingsLeavesNoCache(t *testing.T) {
	a := newApp(t, fakeworker.New(t).URL, t.TempDir(), t.TempDir())
	if _, err := a.sync.ReadMonth(t.Context(), "2026-11"); err != nil {
		t.Fatal(err)
	}
	tt := tester(a)
	click(t, tt, "設定")
	click(t, tt, "清除快取")
	wantTexts(t, tt, "已清除快取")
	if _, ok := a.sync.CachedMonth("2026-11"); ok {
		t.Error("還有快取")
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
	a := newApp(t, offline, t.TempDir(), filepath.Join(t.TempDir(), "沒有這個資料夾"))
	tt := tester(a)
	click(t, tt, "隱藏結餘")
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "設定沒有存下來：") }) {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestALongListLeavesTheTabsInReach(t *testing.T) {
	var rows []screen.HomeRow
	for range 40 {
		id := syncer.NewID()
		rows = append(rows, screen.HomeRow{Key: id, TxID: id, Title: "小籠包", Amount: shown("TWD -180")})
	}
	_, tt := homeShows(t, screen.Home{Days: []screen.HomeDay{{Date: "2026-11-11", Label: "11/11 星期三", Rows: rows}}})
	click(t, tt, "設定")
}
