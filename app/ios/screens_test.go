package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/screen"
)

const screensEnv = "KURAMAI_SCREENS"

type still struct {
	name string
	open func(t *testing.T) *appTester
}

type motionStrip struct {
	name string
	open func(t *testing.T) *appTester
	act  string
}

var motionFrames = []time.Duration{0, 105, 210, 315, 420}

func screenHome(t *testing.T) *appTester {
	day := screen.HomeDay{Date: "2026-11-11", Label: "11/11 星期三", Rows: []screen.HomeRow{
		{Key: "lunch", Title: "小籠包", Detail: "現金", Icon: "soup", Amount: shown("$-180")},
		{Key: "exchange", Title: "換日圓", Detail: "玉山 → 現金（JPY）", Transfer: true, Amount: shown("¥50,000"), HomeNote: "≈ NT$14,500"},
	}}
	_, tt := homeShows(t, screen.Home{Days: []screen.HomeDay{day}})
	return tt
}

func screenApp(t *testing.T) *appTester { return tester(offlineApp(t)) }

func screenEntry(t *testing.T, steps ...string) *appTester {
	_, tt := entryApp(t)
	hidePad(t, tt)
	for _, s := range steps {
		click(t, tt, s)
	}
	return tt
}

func screenCategories(t *testing.T, steps ...string) *appTester {
	_, tt := categoriesShown(t, categorySettings())
	for _, s := range steps {
		click(t, tt, s)
	}
	return tt
}

func stills() []still {
	return []still{
		{"home", screenHome},
		{"stats", func(t *testing.T) *appTester { tt := screenApp(t); click(t, tt, "統計"); return tt }},
		{"accounts", func(t *testing.T) *appTester { tt := screenApp(t); click(t, tt, "帳戶"); return tt }},
		{"settings", func(t *testing.T) *appTester { tt := screenApp(t); click(t, tt, "設定"); return tt }},
		{"entry-calculator", func(t *testing.T) *appTester { _, tt := entryApp(t); return tt }},
		{"entry-expense", func(t *testing.T) *appTester { return screenEntry(t) }},
		{"entry-income", func(t *testing.T) *appTester { return screenEntry(t, "收入") }},
		{"entry-transfer", func(t *testing.T) *appTester { return screenEntry(t, "轉帳") }},
		{"entry-date", func(t *testing.T) *appTester {
			return screenEntry(t, "交易日 今日 2026/11/12 星期四，選擇日期")
		}},
		{"categories-expense", func(t *testing.T) *appTester { return screenCategories(t) }},
		{"categories-income", func(t *testing.T) *appTester { return screenCategories(t, "收入") }},
		{"categories-merchants", func(t *testing.T) *appTester { return screenCategories(t, "店家") }},
		{"categories-tags", func(t *testing.T) *appTester { return screenCategories(t, "標籤") }},
	}
}

func motionStrips() []motionStrip {
	return []motionStrip{
		{"tab-switch", screenApp, "統計"},
		{"month-switch", screenHome, "下個月"},
		{"entry-opens", screenApp, "記一筆"},
		{"entry-kind-switch", func(t *testing.T) *appTester { return screenEntry(t) }, "收入"},
		{"categories-push", func(t *testing.T) *appTester { return screenEntry(t) }, "類別和標籤"},
		{"categories-tab-switch", func(t *testing.T) *appTester { return screenCategories(t) }, "標籤"},
	}
}

func savePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func strip(frames []*image.RGBA) *image.RGBA {
	const gap = 8
	w, h := frames[0].Bounds().Dx(), frames[0].Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, len(frames)*(w+gap)-gap, h))
	draw.Draw(out, out.Bounds(), &image.Uniform{color.RGBA{128, 128, 128, 255}}, image.Point{}, draw.Src)
	for i, f := range frames {
		draw.Draw(out, image.Rect(i*(w+gap), 0, i*(w+gap)+w, h), f, f.Bounds().Min, draw.Src)
	}
	return out
}

func TestScreenCheck(t *testing.T) {
	dir := os.Getenv(screensEnv)
	if dir == "" {
		t.Skip(screensEnv + " 沒有設定：不輸出畫面")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range stills() {
		t.Run(s.name, func(t *testing.T) {
			tt := s.open(t)
			tt.Advance(settleTime)
			savePNG(t, filepath.Join(dir, s.name+".png"), tt.Image())
		})
	}
	for _, m := range motionStrips() {
		t.Run(m.name, func(t *testing.T) {
			tt := m.open(t)
			click(t, tt, m.act)
			var frames []*image.RGBA
			at := time.Duration(0)
			for _, f := range motionFrames {
				tt.Advance(f*time.Millisecond - at)
				at = f * time.Millisecond
				frames = append(frames, tt.Image())
			}
			savePNG(t, filepath.Join(dir, "motion-"+m.name+".png"), strip(frames))
		})
	}
}
