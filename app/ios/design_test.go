package main

import (
	"fmt"
	"image/color"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func designFrontMatter(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(raw), "---", 3)
	if len(parts) < 3 {
		t.Fatal("DESIGN.md 沒有 front matter")
	}
	return parts[1]
}

func designSection(t *testing.T, fm, name string, indent int) []string {
	t.Helper()
	head := strings.Repeat(" ", indent) + name + ":"
	var out []string
	in := false
	for _, line := range strings.Split(fm, "\n") {
		switch {
		case strings.TrimRight(line, " ") == head:
			in = true
		case in && (len(line)-len(strings.TrimLeft(line, " ")) <= indent):
			return out
		case in:
			out = append(out, strings.TrimSpace(line))
		}
	}
	return out
}

var reMotion = regexp.MustCompile(`^([\w-]+): \{ duration: (\d+)ms,(?: delay: (\d+)ms,)? timingFunction: "cubic-bezier\(([^)]*)\)" \}$`)

func TestMotionTokensAreDesignMDs(t *testing.T) {
	lines := designSection(t, designFrontMatter(t), "motion", 0)
	seen := map[string]bool{}
	for _, line := range lines {
		m := reMotion.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("讀不懂 DESIGN.md 的動效 %q", line)
		}
		name := m[1]
		seen[name] = true
		got, ok := motions[name]
		if !ok {
			t.Errorf("motion.go 沒有 %s", name)
			continue
		}
		dur, _ := strconv.Atoi(m[2])
		delay, _ := strconv.Atoi(m[3] + "0")
		var curve [4]float32
		for i, f := range strings.Split(m[4], ",") {
			v, err := strconv.ParseFloat(strings.TrimSpace(f), 32)
			if err != nil {
				t.Fatal(err)
			}
			curve[i] = float32(v)
		}
		want := motionToken{duration: time.Duration(dur) * time.Millisecond, delay: time.Duration(delay/10) * time.Millisecond, curve: curve}
		if got != want {
			t.Errorf("%s 是 %+v，DESIGN.md 是 %+v", name, got, want)
		}
	}
	for name := range motions {
		if !seen[name] {
			t.Errorf("DESIGN.md 沒有 %s", name)
		}
	}
}

var reColor = regexp.MustCompile(`^([\w-]+): "(#[0-9a-f]{6})"$`)

func TestTheDefaultThemesGiveDesignMDsColors(t *testing.T) {
	fm := designFrontMatter(t)
	l := lookOf(screen.DefaultThemeStore())
	for _, mode := range []string{"light", "dark"} {
		r := l.of(mode == "dark")
		byRole := map[string]s.Color{
			"background": r.Background, "surface": r.Surface, "raised": r.Raised, "border": r.Border,
			"text": r.Text, "text-muted": r.TextMuted, "accent": r.Accent, "accent-text": r.AccentText,
			"expense": r.Expense, "income": r.Income, "danger": r.Danger, "quiet": r.Quiet,
		}
		for i, sw := range r.Swatches {
			byRole[fmt.Sprintf("swatch-%d", i+1)] = sw
		}
		lines := designSection(t, fm, mode, 2)
		if len(lines) != len(byRole) {
			t.Fatalf("DESIGN.md 的 %s 有 %d 個顏色，roles 有 %d 個", mode, len(lines), len(byRole))
		}
		for _, line := range lines {
			m := reColor.FindStringSubmatch(line)
			if m == nil {
				t.Fatalf("讀不懂 DESIGN.md 的顏色 %q", line)
			}
			if got := byRole[m[1]]; got != s.Hex(m[2]) {
				t.Errorf("%s %s 是 %v，DESIGN.md 是 %s", mode, m[1], got, m[2])
			}
		}
	}
}

func TestTheWindowThemeTakesTheThemesColors(t *testing.T) {
	r := lookOf(screen.DefaultThemeStore()).dark
	th := uiTheme(r, true)
	if !th.Dark || th.Background != s.Hex("#0b161a") || th.Accent != s.Hex("#47bbdf") || th.TextMuted != s.Hex("#82959b") || th.Danger != s.Hex("#fd9b9b") {
		t.Errorf("深色主題 %+v 沒有用蔚藍漂流的顏色", th)
	}
}

func TestBoxesHaveRoundCornersAndCapsulesRoundEnds(t *testing.T) {
	a := offlineApp(t)
	th := a.state.ThemeState.Themes.Peek()
	th.Appearance = screen.AppearanceDark
	a.state.ThemeState.Themes.Set(th)
	tt := ui.NewTester(func() {
		a.initSignals()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10), s.Gap(10), s.Background(s.RGB(0, 0, 0))).Children(func() {
			a.rounded(ui.Row().Style(s.Width(200), s.Height(100)), func(roles) s.Color { return s.RGB(255, 255, 255) }, cardRadius)
			a.rounded(ui.Row().Style(s.Width(200), s.Height(40)), func(roles) s.Color { return s.RGB(255, 255, 255) }, capsule)
			a.rounded(ui.Row().Style(s.Width(200), s.Height(60)), func(roles) s.Color { return s.RGB(255, 255, 255) }, sheetRadius, sheetRadius, 0, 0)
		})
	}, 220, 260)
	tt.Frame()
	img := tt.Image()
	white := func(x, y int) bool { c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA); return c.R > 200 }
	for _, p := range []struct {
		x, y int
		in   bool
		what string
	}{
		{11, 11, false, "方框的角"}, {110, 60, true, "方框中間"}, {14, 30, true, "方框的左邊"},
		{12, 121, false, "膠囊的左端上角"}, {11, 140, true, "膠囊左端中間"},
		{11, 171, false, "Bottom Sheet 上角"}, {11, 228, true, "Bottom Sheet 下角"},
	} {
		if got := white(p.x, p.y); got != p.in {
			t.Errorf("%s (%d, %d) 有填色是 %v，要 %v", p.what, p.x, p.y, got, p.in)
		}
	}
}

func near(c color.RGBA, hex string) bool {
	want := s.Hex(hex)
	d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
	return d(c.R, want.R) <= 3 && d(c.G, want.G) <= 3 && d(c.B, want.B) <= 3
}

func TestTheTabCapsuleIsDrawnAsACapsuleOnTheBackground(t *testing.T) {
	enableMotion(t)
	a := offlineApp(t)
	th := a.state.ThemeState.Themes.Peek()
	th.Appearance = screen.AppearanceDark
	a.state.ThemeState.Themes.Set(th)
	tt := tester(a)
	tt.Frame()
	box, ok := tt.Find("分頁")
	if !ok {
		t.Fatal("找不到分頁膠囊")
	}
	if box.W != capsuleWidth || box.H != capsuleHeight {
		t.Errorf("分頁膠囊 %gx%g，要 %dx%d", box.W, box.H, capsuleWidth, capsuleHeight)
	}
	img := tt.Image()
	px := func(x, y float32) color.RGBA {
		sc := float32(img.Bounds().Dx()) / 402
		return img.RGBAAt(int(x*sc), int(y*sc))
	}
	if c := px(box.X+2, box.Y+2); !near(c, "#0b161a") {
		t.Errorf("膠囊外的角是 %v，要背景 #0b161a", c)
	}
	if c := px(box.X+3, box.Y+box.H/2); !near(c, "#152227") {
		t.Errorf("膠囊左端是 %v，要 72%% 的表面 #152227", c)
	}
}

func TestMonthGridLaysAMonthInSixWeeksFromSunday(t *testing.T) {
	nov := screen.MonthWeeks("2026-11")
	if nov[0][0] != "2026-11-01" || nov[4][1] != "2026-11-30" || nov[4][2] != "" || nov[5] != [7]string{} {
		t.Errorf("2026 年 11 月排成 %v", nov)
	}
	aug := screen.MonthWeeks("2026-08")
	if aug[0][5] != "" || aug[0][6] != "2026-08-01" || aug[5][1] != "2026-08-31" {
		t.Errorf("2026 年 8 月排成 %v", aug)
	}
}

func TestMonthGridPicksADay(t *testing.T) {
	a := offlineApp(t)
	picked := ui.NewSignal("2026-11-12")
	tt := ui.NewTester(func() {
		a.initSignals()
		a.monthGrid("2026-11", picked.Get, func() string { return today }, picked.Set)
	}, 402, 874)
	if !tt.Checked("11 月 12 日") {
		t.Error("選的日子沒有標出來")
	}
	if err := tt.Click("11 月 20 日"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if picked.Peek() != "2026-11-20" || !tt.Checked("11 月 20 日") || tt.Checked("11 月 12 日") {
		t.Errorf("點 11/20 後選的是 %s", picked.Peek())
	}
	for _, w := range weekdayNames {
		if !tt.HasText(w) {
			t.Errorf("沒有星期%s", w)
		}
	}
}

func TestAToastLeavesAfterItsTime(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	a.showToast("已儲存")
	tt.Frame()
	wantTexts(t, tt, "已儲存")
	tt.Advance(toastShown + 500*time.Millisecond)
	tt.Frame()
	noTexts(t, tt, "已儲存")
}

func TestAPageShowsAtMostTwoFloatingActions(t *testing.T) {
	a := offlineApp(t)
	pressed := ""
	tt := ui.NewTester(func() {
		a.initSignals()
		a.floatingActions(
			floatingAction{label: "轉帳", icon: transferIcon, do: func() { pressed = "轉帳" }},
			floatingAction{label: "盤點", icon: checkIcon, do: func() { pressed = "盤點" }},
			floatingAction{label: "第三個", icon: addIcon, do: func() {}},
		)
	}, 402, 874)
	if _, ok := tt.Find("第三個"); ok {
		t.Error("懸浮動作超過 2 個")
	}
	if err := tt.Click("盤點"); err != nil || pressed != "盤點" {
		t.Errorf("按「盤點」得到 %q（%v）", pressed, err)
	}
	box, _ := tt.Find("轉帳")
	if bottom := box.Y + box.H; bottom != 874-floatOffset {
		t.Errorf("懸浮動作底邊在 %g，要離底邊 %d", bottom, floatOffset)
	}
}

func TestTheStatsTabShowsAPlaceholderUntilTheLedgerIsRead(t *testing.T) {
	_, tt := homeShows(t, screen.Home{})
	click(t, tt, "統計")
	wantTexts(t, tt, "支出", "收入", "結餘", "載入中")
	noTexts(t, tt, "近 6 個月")
}

func TestTheFiveAreasAreInTheTabCapsule(t *testing.T) {
	_, tt := homeShows(t, screen.Home{})
	for _, name := range []string{"首頁", "統計", "記一筆", "帳戶", "設定"} {
		if _, ok := tt.Find(name); !ok {
			t.Errorf("分頁膠囊沒有「%s」", name)
		}
	}
}
