package main

import (
	"testing"
	"time"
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
