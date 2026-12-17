package main

import (
	"image/color"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func checkIconSVG(t *testing.T, name string, icon *ui.SVG) {
	t.Helper()
	if icon == nil {
		t.Errorf("%s 沒有載入", name)
		return
	}
	w, h := icon.Size()
	if w <= 0 || h <= 0 {
		t.Errorf("%s 尺寸無效：%.1fx%.1f", name, w, h)
	}
	if bad := icon.Unsupported(); len(bad) > 0 {
		t.Errorf("%s 包含不支援的 SVG 元素：%v", name, bad)
	}
}

func TestEveryIconCodeHasOneSVG(t *testing.T) {
	for _, code := range rules.Icons {
		icon, ok := categoryIcons[code]
		if !ok {
			t.Errorf("代碼 %q 沒有圖示", code)
			continue
		}
		checkIconSVG(t, code, icon)
	}
	if len(categoryIcons) != len(rules.Icons) {
		t.Errorf("有 %d 個分類圖示，代碼有 %d 個", len(categoryIcons), len(rules.Icons))
	}
}

func TestTheAreasNavigationAndSyncIconsAreLoaded(t *testing.T) {
	for name, icon := range uiIcons {
		checkIconSVG(t, name, icon)
	}
	if len(uiIcons) != 49 {
		t.Errorf("UI 圖示有 %d 個，要 49 個", len(uiIcons))
	}
	if offlineIcon == nil || offlineIcon != cloudIcon {
		t.Error("offlineIcon 必須共用 cloudIcon")
	}
}

func TestASubcategoryWithoutAnIconShowsEllipsis(t *testing.T) {
	if categoryIcon("") != categoryIcons["ellipsis"] || categoryIcon("沒有這個") != categoryIcons["ellipsis"] {
		t.Error("沒有圖示的子類別不是 ellipsis")
	}
}

func TestKubaiLineIconFollowsTextColor(t *testing.T) {
	tint := s.RGB(0xE0, 0x20, 0x20)
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(48), s.Height(48), s.Background(s.RGB(0xFF, 0xFF, 0xFF)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(homeIcon).Style(s.FontSize(24), s.TextColor(tint))
		})
	}, 48, 48)
	img := tt.Image()
	b := img.Bounds()
	tinted := 0
	dark := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			if c.R > 180 && c.G < 100 && c.B < 100 {
				tinted++
			}
			if c.R < 50 && c.G < 50 && c.B < 50 {
				dark++
			}
		}
	}
	if tinted == 0 {
		t.Fatalf("Kubai line 圖示未套用 TextColor（tinted=%d, dark=%d）", tinted, dark)
	}
	if dark > 0 {
		t.Fatalf("Kubai line 圖示殘留未著色的黑色筆畫（tinted=%d, dark=%d）", tinted, dark)
	}
}
