package main

import (
	"image/color"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/screen"
)

func xOf(t *testing.T, tt *appTester, text string) float32 {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("找不到 %q：texts %q", text, tt.Texts())
	}
	return r.X
}

func TestTheEntryFormSlidesWithItsKindPage(t *testing.T) {
	enableMotion(t)
	_, tt := entryApp(t)
	rest := xOf(t, tt, "付款")
	click(t, tt, "收入")
	tt.Advance(150 * time.Millisecond)
	if out, in := xOf(t, tt, "付款"), xOf(t, tt, "存入"); out >= rest || in <= rest {
		t.Errorf("切到收入的途中：支出表單在 %v，收入表單在 %v，靜止時在 %v", out, in, rest)
	}
	tt.Advance(settleTime)
	if in := xOf(t, tt, "存入"); in != rest {
		t.Errorf("切完後收入表單在 %v，要在 %v", in, rest)
	}
	noTexts(t, tt, "付款")
}

func TestManageTabsPushTheOldListAside(t *testing.T) {
	enableMotion(t)
	_, tt := categoriesShown(t, categorySettings())
	const food, pay = "飲食的動作", "薪水的動作"
	tt.Advance(settleTime)
	rest := xOf(t, tt, food)
	click(t, tt, "收入")
	tt.Advance(150 * time.Millisecond)
	if out, in := xOf(t, tt, food), xOf(t, tt, pay); out >= rest || in <= rest {
		t.Errorf("切到收入的途中：支出在 %v，收入在 %v，靜止時在 %v", out, in, rest)
	}
	tt.Advance(settleTime)
	noTexts(t, tt, food)
	click(t, tt, "支出")
	tt.Advance(150 * time.Millisecond)
	if out, in := xOf(t, tt, pay), xOf(t, tt, food); out <= rest || in >= rest {
		t.Errorf("切回支出的途中：收入在 %v，支出在 %v，要往右推", out, in)
	}
}

func TestEditingATransferSlidesTheEntryUpFromTheBottom(t *testing.T) {
	enableMotion(t)
	_, tt := editing(t, stored(t, transfer(nil)), "提款")
	moving, ok := tt.Find("交易種類")
	if !ok {
		t.Fatal("修改表單沒有打開")
	}
	tt.Advance(settleTime)
	rest, _ := tt.Find("交易種類")
	if moving.X != rest.X || moving.Y <= rest.Y {
		t.Errorf("記帳頁進場時在 (%v, %v)，停在 (%v, %v)：要從下面上來", moving.X, moving.Y, rest.X, rest.Y)
	}
}

func TestAnEarlierMonthPushesTheListRightAndALaterOneLeft(t *testing.T) {
	enableMotion(t)
	day := screen.HomeDay{Date: "2026-11-11", Label: "11/11 星期三", Rows: []screen.HomeRow{{Key: "lunch", Title: "小籠包", Icon: "soup", Amount: shown("$-180")}}}
	_, tt := homeShows(t, screen.Home{Days: []screen.HomeDay{day}})
	rest := xOf(t, tt, "小籠包")
	openMonths(t, tt)
	click(t, tt, "10 月")
	tt.Advance(150 * time.Millisecond)
	if x := xOf(t, tt, "小籠包"); x <= rest {
		t.Errorf("換到 10 月的途中，11 月的清單在 %v，要往右離開 %v", x, rest)
	}
	tt.Advance(settleTime)
	tt.app.state.HomeState.Home.Set(screen.Home{Ready: true, Days: []screen.HomeDay{{Date: "2026-10-05", Label: "10/5 星期一", Rows: []screen.HomeRow{{Key: "oct", Title: "十月薪資", Amount: shown("$1")}}}}})
	tt.Frame()
	openMonths(t, tt)
	click(t, tt, "11 月")
	tt.Advance(150 * time.Millisecond)
	if r, ok := tt.Find("十月薪資"); ok && r.X >= 0 {
		t.Errorf("換到 11 月的途中，10 月的清單在 %v，要往左離開", r.X)
	}
}

func TestTheSelectedTabBackgroundSlidesToTheNewTab(t *testing.T) {
	enableMotion(t)
	a := offlineApp(t)
	th := a.state.ThemeState.Themes.Peek()
	th.Appearance = screen.AppearanceDark
	a.state.ThemeState.Themes.Set(th)
	tt := tester(a)
	tt.Frame()
	home, _ := tt.Find("首頁")
	stats, ok := tt.Find("統計")
	if !ok {
		t.Fatal("找不到統計分頁")
	}
	px := func(x float32) color.RGBA {
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 402
		return img.RGBAAt(int(x*sc), int((stats.Y+4)*sc))
	}
	homeX, statsX := home.X+home.W/2, stats.X+stats.W/2
	selected, plain := px(homeX), px(statsX)
	if selected == plain {
		t.Fatal("選取的分頁和沒選的分頁同色")
	}
	click(t, tt, "統計")
	tt.Advance(motion("indicator").duration / 2)
	if px(homeX) == selected && px(statsX) == plain {
		t.Error("切換途中選取色還停在首頁，沒有滑動")
	}
	tt.Advance(settleTime)
	if px(statsX) != selected || px(homeX) != plain {
		t.Errorf("切換後統計 %v、首頁 %v：選取色要移到統計", px(statsX), px(homeX))
	}
}
