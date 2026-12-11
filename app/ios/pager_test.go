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

func TestTheNextMonthPushesTheListLeftAndThePreviousRight(t *testing.T) {
	day := screen.HomeDay{Date: "2026-11-11", Label: "11/11 星期三", Rows: []screen.HomeRow{{Key: "lunch", Title: "小籠包", Icon: "soup", Amount: shown("$-180")}}}
	_, tt := homeShows(t, screen.Home{Days: []screen.HomeDay{day}})
	rest := xOf(t, tt, "小籠包")
	click(t, tt, "下個月")
	tt.Advance(150 * time.Millisecond)
	if x := xOf(t, tt, "小籠包"); x >= rest {
		t.Errorf("換到下個月的途中，這個月的清單在 %v，要往左離開 %v", x, rest)
	}
	tt.Advance(settleTime)
	click(t, tt, "上個月")
	tt.Advance(150 * time.Millisecond)
	if r, ok := tt.Find("11/11 星期三"); ok && r.X <= 0 {
		t.Errorf("換回上個月的途中，清單在 %v，要從左邊進來", r.X)
	}
}

func TestASelectedTabFadesInsteadOfJumping(t *testing.T) {
	a := offlineApp(t)
	a.state.Themes.Appearance = screen.AppearanceDark
	tt := tester(a)
	tt.Frame()
	box, ok := tt.Find("統計")
	if !ok {
		t.Fatal("找不到統計分頁")
	}
	px := func() color.RGBA {
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 402
		return img.RGBAAt(int((box.X+box.W/2)*sc), int((box.Y+4)*sc))
	}
	before := px()
	click(t, tt, "統計")
	tt.Advance(50 * time.Millisecond)
	mid := px()
	tt.Advance(settleTime)
	after := px()
	if before == after || mid == before || mid == after {
		t.Errorf("選取色：之前 %v，途中 %v，之後 %v：要漸變", before, mid, after)
	}
}
