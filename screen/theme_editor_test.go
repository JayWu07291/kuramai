package screen_test

import (
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/screen"
)

func TestAppearanceAndPickedThemesApplyAtOnce(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenThemes()
	a.SetAppearance(screen.AppearanceDark)
	a.OpenThemePicker(true)
	a.PickTheme("juniper")
	a.OpenThemePicker(false)
	a.PickTheme("paper")
	st := a.ThemeState.Themes.Peek()
	if st.Appearance != screen.AppearanceDark || st.DarkThemeID != "juniper" || st.LightThemeID != "paper" {
		t.Errorf("主題設定是 %+v，要深色、墨竹、宣紙", st)
	}
	if !a.ThemePicked("paper") || a.ThemePicked("sky") {
		t.Error("淺色選單沒有標出宣紙")
	}
}

func TestANewThemeCopiesTheThemeInUseAndSavesWithWarnings(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenThemePicker(true)
	a.PickTheme("amber")
	a.NewTheme()
	d := a.ThemeState.ThemeDraft.Peek()
	if d == nil || d.Editing() || d.Name.Peek() != "琥珀夜 副本" || d.Color("accent") != "#f5b75b" || d.Color("swatch-1") != "#bd8c6b" {
		t.Fatalf("新主題的草稿是 %+v", d)
	}
	if d.Dirty() {
		t.Error("還沒修改的草稿算成有修改")
	}
	if !d.SetColor("text-muted", "#33444A") || d.Color("text-muted") != "#33444a" {
		t.Errorf("次要文字改成 %s，要 #33444a", d.Color("text-muted"))
	}
	if d.SetColor("text", "#12345") || d.SetColor("swatch-11", "#123456") {
		t.Error("不合法的色碼或色票號碼被接受了")
	}
	d.SetColor("swatch-3", "#2a211a")
	w := d.Warnings()
	if w["text-muted"] == "" || w["swatch-3"] == "" || w["text"] != "" {
		t.Errorf("警告是 %q，要次要文字和色票 3 各有 1 則", w)
	}
	if !d.Dirty() || !d.CanSave() {
		t.Error("有低對比警告的草稿要能存檔")
	}
	if !a.SaveThemeDraft() {
		t.Fatal("存檔失敗")
	}
	st := a.ThemeState.Themes.Peek()
	if len(st.CustomThemes) != 1 || st.DarkThemeID != st.CustomThemes[0].ID || st.CustomThemes[0].Colors["text-muted"] != "#33444a" {
		t.Errorf("存檔後的主題設定是 %+v", st)
	}
	if a.ThemeState.ThemeDraft.Peek() != nil {
		t.Error("存檔後草稿還開著")
	}
	a.NewTheme()
	if got := a.ThemeState.ThemeDraft.Peek().Name.Peek(); got != "琥珀夜 副本 副本" {
		t.Errorf("複製自訂主題的名稱是 %s", got)
	}
	a.ThemeState.ThemeDraft.Peek().Name.Set("琥珀夜 副本")
	a.CloseThemeDraft()
	a.PickTheme("amber")
	a.NewTheme()
	if got := a.ThemeState.ThemeDraft.Peek().Name.Peek(); got != "琥珀夜 副本 2" {
		t.Errorf("名稱重複時是 %s，要琥珀夜 副本 2", got)
	}
}

func TestAContrastJustUnderTheLimitNeverReadsAsTheLimit(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenThemePicker(false)
	a.NewTheme()
	d := a.ThemeState.ThemeDraft.Peek()
	d.SetColor("text", "#777773")
	if got := d.Warnings()["text"]; got != "在背景上的對比 4.49:1，低於 4.5:1" {
		t.Errorf("文字的警告是 %q", got)
	}
}

func TestAccentTextOnSurfaceIsCheckedToo(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenThemePicker(true)
	a.NewTheme()
	d := a.ThemeState.ThemeDraft.Peek()
	d.SetColor("background", "#000000")
	d.SetColor("surface", "#757575")
	d.SetColor("accent", "#757575")
	if got := d.Warnings()["accent"]; got != "在表面上的對比 1.00:1，低於 4.5:1" {
		t.Errorf("主色的警告是 %q", got)
	}
}

func TestAThemeNeedsANameToSave(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenThemePicker(false)
	a.NewTheme()
	a.ThemeState.ThemeDraft.Peek().Name.Set("   ")
	if a.ThemeState.ThemeDraft.Peek().CanSave() || a.SaveThemeDraft() {
		t.Error("沒有名稱的主題存檔了")
	}
	if len(a.ThemeState.Themes.Peek().CustomThemes) != 0 {
		t.Error("沒有名稱的主題被加進自訂主題")
	}
}

func savedTheme(t *testing.T, a *screen.App, dark bool) screen.Theme {
	t.Helper()
	a.OpenThemePicker(dark)
	a.NewTheme()
	if !a.SaveThemeDraft() {
		t.Fatal("存檔失敗")
	}
	return a.ThemeState.Themes.Peek().Active(dark)
}

func TestEditingACustomThemeKeepsItAndDeletingItFallsBackToTheDefault(t *testing.T) {
	a := newApp(screen.Preferences{})
	light := savedTheme(t, a, false)
	dark := savedTheme(t, a, true)
	a.EditTheme(dark.ID)
	d := a.ThemeState.ThemeDraft.Peek()
	if d == nil || !d.Editing() || d.Name.Peek() != dark.Name {
		t.Fatalf("編輯的草稿是 %+v", d)
	}
	d.Name.Set("夜")
	d.SetColor("accent", "#ff8800")
	a.SaveThemeDraft()
	st := a.ThemeState.Themes.Peek()
	if len(st.CustomThemes) != 2 || st.CustomThemes[1].ID != dark.ID || st.CustomThemes[1].Name != "夜" || st.CustomThemes[1].Colors["accent"] != "#ff8800" {
		t.Errorf("編輯後的自訂主題是 %+v", st.CustomThemes)
	}
	a.EditTheme(dark.ID)
	a.ThemeState.ThemeDraft.Peek().Name.Set(" 改名中 ")
	if got := a.ThemeState.ThemeDraft.Peek().Label(); got != "改名中" {
		t.Errorf("草稿的名稱是 %q，要「改名中」", got)
	}
	a.DeleteTheme(dark.ID)
	st = a.ThemeState.Themes.Peek()
	if len(st.CustomThemes) != 1 || st.DarkThemeID != "default-dark" || st.LightThemeID != light.ID {
		t.Errorf("刪除使用中的深色主題後是 %+v", st)
	}
	if a.ThemeState.ThemeDraft.Peek() != nil {
		t.Error("刪除後草稿還開著")
	}
}

func TestPastingThemeTextReplacesTheColorsOrNamesTheBadLine(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenThemePicker(true)
	a.NewTheme()
	d := a.ThemeState.ThemeDraft.Peek()
	text := screen.ExportThemeText(builtinTheme(t, "midnight"))
	bad := strings.Replace(text, "income = #8ec899", "income = #8ec89", 1)
	if d.Paste(bad) {
		t.Fatal("錯誤的主題文字被接受了")
	}
	if got := d.PasteError.Peek(); got != "第 9 行：income 的色碼要是 #rrggbb" {
		t.Errorf("錯誤訊息是 %q", got)
	}
	if d.Color("background") != "#0b161a" {
		t.Error("錯誤的主題文字改了顏色")
	}
	if !d.Paste(text) || d.PasteError.Peek() != "" || d.Color("background") != "#0d1321" || d.Color("swatch-1") != "#bd8c6b" {
		t.Errorf("貼上午夜藍後背景是 %s、錯誤是 %q", d.Color("background"), d.PasteError.Peek())
	}
	if d.Text() != text {
		t.Errorf("複製的文字是\n%s", d.Text())
	}
	d.SetColor("text", "#ffffff")
	if d.PasteError.Peek() != "" {
		t.Error("改色後還留著貼上的錯誤")
	}
}

func builtinTheme(t *testing.T, id string) screen.Theme {
	t.Helper()
	for _, th := range screen.BuiltinThemes() {
		if th.ID == id {
			return th
		}
	}
	t.Fatalf("沒有主題 %s", id)
	return screen.Theme{}
}

func TestAPickerListsOnlyThemesOfItsMode(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenThemePicker(false)
	var ids []string
	for _, g := range []string{"default", "builtin", "custom"} {
		for _, th := range a.ThemeChoices(a.ThemePicker(), g) {
			ids = append(ids, th.ID)
		}
	}
	want := []string{"default-light", "paper", "sky", "tundra", "lilac"}
	if len(ids) != len(want) {
		t.Fatalf("淺色選單列出 %v，要 %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Errorf("淺色選單列出 %v，要 %v", ids, want)
		}
	}
}
