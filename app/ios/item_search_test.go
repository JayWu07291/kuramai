package main

import "testing"

func TestSearchingTheMoreListFindsAnItemAndBringsItsLastAmount(t *testing.T) {
	a, tt := lunchItems(t)
	click(t, tt, "更多品項")
	tt.Frame()
	click(t, tt, "搜尋品項")
	tt.Type("牛肉")
	tt.Frame()
	noButtons(t, tt, "選 便當", "選 鍋貼")
	click(t, tt, "選 牛肉麵")
	tt.Frame()
	if a.entry.sheet.Peek() != sheetNone {
		t.Errorf("選了以後 sheet %v", a.entry.sheet.Peek())
	}
	wantTexts(t, tt, "牛肉麵", "$160")
}

func TestASearchWithNoMatchSaysSo(t *testing.T) {
	_, tt := lunchItems(t)
	click(t, tt, "更多品項")
	tt.Frame()
	click(t, tt, "搜尋品項")
	tt.Type("壽司")
	tt.Frame()
	wantTexts(t, tt, "沒有符合「壽司」的品項")
}
