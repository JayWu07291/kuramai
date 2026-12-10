package screen_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/screen"
)

func TestThereAreTwoDefaultAndElevenBuiltinThemes(t *testing.T) {
	count := map[string]int{}
	var ids []string
	for _, th := range screen.BuiltinThemes() {
		count[th.Group+"/"+th.Mode]++
		ids = append(ids, th.ID)
	}
	want := map[string]int{"default/dark": 1, "default/light": 1, "builtin/dark": 7, "builtin/light": 4}
	for k, n := range want {
		if count[k] != n {
			t.Errorf("%s 有 %d 套，要 %d 套", k, count[k], n)
		}
	}
	for _, id := range []string{"default-dark", "default-light", "lantiao-dark", "juniper", "amber", "wisteria", "graphite", "midnight", "terracotta", "paper", "sky", "tundra", "lilac"} {
		if !slices.Contains(ids, id) {
			t.Errorf("沒有主題 %s", id)
		}
	}
}

func TestEveryBuiltinThemePassesTextAndSwatchContrast(t *testing.T) {
	for _, th := range screen.BuiltinThemes() {
		if len(th.Colors) != 10 {
			t.Errorf("%s 有 %d 個具名色，要 10 個", th.ID, len(th.Colors))
		}
		if w := screen.ContrastWarnings(th); len(w) > 0 {
			t.Errorf("%s 的對比不夠：%v", th.ID, w)
		}
	}
}

func TestDefaultThemesMatchTheDesignTokens(t *testing.T) {
	dark, light := builtin(t, "default-dark"), builtin(t, "default-light")
	if dark.Name != "蔚藍漂流" || dark.Colors["background"] != "#0b161a" || dark.Swatches[0] != "#e6a078" {
		t.Errorf("預設深色是 %+v", dark)
	}
	if light.Name != "藍調" || light.Colors["accent"] != "#017bad" || light.Swatches[9] != "#7b7367" {
		t.Errorf("預設淺色是 %+v", light)
	}
	if got := builtin(t, "juniper").Swatches[0]; got != "#bd8c6b" {
		t.Errorf("墨竹的色票 1 是 %s，要深色內建色票 #bd8c6b", got)
	}
	if got := builtin(t, "lilac").Swatches[0]; got != "#a67351" {
		t.Errorf("薄霧紫的色票 1 是 %s，要淺色內建色票 #a67351", got)
	}
}

func TestDerivedColorsMixTowardText(t *testing.T) {
	d := screen.DeriveColors(builtin(t, "default-dark"))
	want := screen.DerivedColors{
		Raised: "#324045", ButtonPrimaryDisabled: "#275362", ButtonPrimaryDisText: "#69777c",
		Quiet: "#9aa4b8", PressedSurface: "#324045", PressedRaised: "#47555a",
	}
	if d != want {
		t.Errorf("預設深色的衍生色是 %+v，要 %+v", d, want)
	}
	l := screen.DeriveColors(builtin(t, "default-light"))
	if l.Raised != "#ffffff" || l.Quiet != "#7a869d" {
		t.Errorf("預設淺色的 raised 是 %s、quiet 是 %s，要 #ffffff 和 #7a869d", l.Raised, l.Quiet)
	}
	if got := screen.DeriveColors(builtin(t, "paper")).Raised; got != "#d6d1c6" {
		t.Errorf("宣紙的 raised 是 %s，要 #d6d1c6", got)
	}
}

func TestThemeTextHasTwentyLinesInKeyOrder(t *testing.T) {
	text := screen.ExportThemeText(builtin(t, "default-dark"))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) != 20 || lines[0] != "background = #0b161a" || lines[9] != "danger = #fd9b9b" || lines[10] != "swatch-1 = #e6a078" || lines[19] != "swatch-10 = #98acb3" {
		t.Errorf("匯出的文字是\n%s", text)
	}
}

func TestPastedThemeTextAcceptsAnyOrderCaseAndCRLF(t *testing.T) {
	th := builtin(t, "midnight")
	lines := strings.Split(strings.TrimRight(screen.ExportThemeText(th), "\n"), "\n")
	slices.Reverse(lines)
	lines[0] = "  " + strings.ToUpper(lines[0]) + "  "
	lines[0] = strings.Replace(lines[0], "SWATCH-10", "swatch-10", 1)
	colors, swatches, line, err := screen.ParseThemeText(strings.Join(lines, "\r\n") + "\r\n")
	if err != nil {
		t.Fatalf("第 %d 行：%v", line, err)
	}
	if !maps.Equal(colors, th.Colors) || swatches != th.Swatches {
		t.Errorf("讀回 %v %v，要 %v %v", colors, swatches, th.Colors, th.Swatches)
	}
}

func TestPastedThemeTextRejectsTheWholeTextAtTheBadLine(t *testing.T) {
	good := strings.Split(strings.TrimRight(screen.ExportThemeText(builtin(t, "sky")), "\n"), "\n")
	with := func(i int, line string) string {
		l := slices.Clone(good)
		l[i] = line
		return strings.Join(l, "\n")
	}
	for name, c := range map[string]struct {
		raw  string
		line int
	}{
		"色碼少一位":    {with(3, "text = #12345"), 4},
		"色碼不是十六進位": {with(0, "background = #12345g"), 1},
		"未知的鍵":     {with(5, "accent2 = #123456"), 6},
		"鍵名大小寫不同":  {with(5, "Accent = #123456"), 6},
		"重複的鍵":     {with(7, "text = #123456"), 8},
		"空行":       {with(2, ""), 3},
		"註解":       {with(2, "# border"), 3},
		"缺一行":      {strings.Join(good[:19], "\n"), 20},
		"沒有等號":     {with(10, "swatch-1 #123456"), 11},
		"結尾空行":     {strings.Join(good, "\n") + "\n\n", 21},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, line, err := screen.ParseThemeText(c.raw)
			if err == nil || line != c.line {
				t.Errorf("錯在第 %d 行（%v），要第 %d 行", line, err, c.line)
			}
		})
	}
}

func TestLowContrastThemeWarnsButStaysUsable(t *testing.T) {
	th := builtin(t, "default-dark")
	th.Colors = maps.Clone(th.Colors)
	th.Colors["text-muted"] = "#33444a"
	th.Swatches[2] = "#1a282d"
	w := screen.ContrastWarnings(th)
	if len(w) != 4 || !strings.Contains(w[1], "次要文字在表面") || !strings.Contains(w[3], "色票 3 在表面") {
		t.Errorf("警告是 %q，要次要文字和色票 3 在背景、表面上各 1 則", w)
	}
}

func TestThemeStoreSurvivesASaveAndStartsAtTheDefaults(t *testing.T) {
	dir := t.TempDir()
	if got := screen.LoadThemes(dir); !equalStores(got, screen.DefaultThemeStore()) {
		t.Errorf("沒有 themes.json 時讀到 %+v", got)
	}
	custom := builtin(t, "amber")
	custom.ID, custom.Name, custom.Group = "my-amber", "我的琥珀", "custom"
	s := screen.ThemeStore{Appearance: "dark", LightThemeID: "sky", DarkThemeID: "my-amber", CustomThemes: []screen.Theme{custom}}
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	if got := screen.LoadThemes(dir); !equalStores(got, s) {
		t.Errorf("存檔後讀回 %+v，要 %+v", got, s)
	}
	if got := s.Active(true); got.ID != "my-amber" {
		t.Errorf("深色使用 %s，要 my-amber", got.ID)
	}
	if err := os.WriteFile(filepath.Join(dir, "themes.json"), []byte("{壞掉"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := screen.LoadThemes(dir); !equalStores(got, screen.DefaultThemeStore()) {
		t.Errorf("themes.json 壞掉時讀到 %+v", got)
	}
}

func TestABrokenCustomThemeIsDroppedWhenLoaded(t *testing.T) {
	dir := t.TempDir()
	good := builtin(t, "amber")
	good.ID, good.Group = "mine", "custom"
	broken := good
	broken.ID, broken.Colors = "broken", maps.Clone(good.Colors)
	delete(broken.Colors, "accent")
	badSwatch := good
	badSwatch.ID = "bad-swatch"
	badSwatch.Swatches[4] = "red"
	if err := (screen.ThemeStore{Appearance: "neon", DarkThemeID: "broken", CustomThemes: []screen.Theme{good, broken, badSwatch}}).Save(dir); err != nil {
		t.Fatal(err)
	}
	s := screen.LoadThemes(dir)
	if len(s.CustomThemes) != 1 || s.CustomThemes[0].ID != "mine" {
		t.Errorf("讀到的自訂主題 %+v，要只留下 mine", s.CustomThemes)
	}
	if s.Appearance != screen.AppearanceSystem || s.LightThemeID != "default-light" {
		t.Errorf("外觀 %q、淺色主題 %q，要跟隨系統和 default-light", s.Appearance, s.LightThemeID)
	}
	if d := screen.DeriveColors(s.Active(true)); d.Raised == "" {
		t.Error("壞掉的主題被刪掉後，深色主題沒有衍生色")
	}
}

func TestAMissingThemeFallsBackToTheDefault(t *testing.T) {
	s := screen.DefaultThemeStore()
	s.DarkThemeID, s.LightThemeID = "deleted", "deleted"
	if s.Active(true).ID != "default-dark" || s.Active(false).ID != "default-light" {
		t.Errorf("找不到主題時用 %s、%s", s.Active(true).ID, s.Active(false).ID)
	}
}

func equalStores(a, b screen.ThemeStore) bool {
	if a.Appearance != b.Appearance || a.LightThemeID != b.LightThemeID || a.DarkThemeID != b.DarkThemeID || len(a.CustomThemes) != len(b.CustomThemes) {
		return false
	}
	for i := range a.CustomThemes {
		x, y := a.CustomThemes[i], b.CustomThemes[i]
		if x.ID != y.ID || x.Name != y.Name || x.Mode != y.Mode || x.Group != y.Group || !maps.Equal(x.Colors, y.Colors) || x.Swatches != y.Swatches {
			return false
		}
	}
	return true
}

func builtin(t *testing.T, id string) screen.Theme {
	t.Helper()
	i := slices.IndexFunc(screen.BuiltinThemes(), func(th screen.Theme) bool { return th.ID == id })
	if i < 0 {
		t.Fatalf("沒有主題 %s", id)
	}
	return screen.BuiltinThemes()[i]
}
