package main

import (
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func themeApp(t *testing.T) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	th := a.state.ThemeState.Themes.Peek()
	th.Appearance = screen.AppearanceDark
	a.state.ThemeState.Themes.Set(th)
	tt := tester(a)
	tap(t, tt, "設定", "主題，蔚藍漂流")
	return a, tt
}

func TestAppearanceAndAPickedThemeApplyAtOnceAndStayOnThisDevice(t *testing.T) {
	a, tt := themeApp(t)
	wantTexts(t, tt, "外觀", "跟隨系統", "淺色", "深色", "淺色模式", "深色模式")
	tap(t, tt, "淺色")
	if !tt.Checked("淺色") {
		t.Error("按了淺色，外觀沒有換成淺色")
	}
	tap(t, tt, "深色模式：蔚藍漂流")
	wantTexts(t, tt, "深色主題", "預設", "內建")
	tap(t, tt, "墨竹")
	tt.Advance(settleTime)
	if _, ok := tt.Find("墨竹，使用中"); !ok {
		t.Errorf("選單沒有標出墨竹：%q", tt.Texts())
	}
	if got := a.shell.look.Peek().dark.Accent; got != s.Hex("#7ad4a5") {
		t.Errorf("深色主色是 %v，要墨竹的 #7ad4a5", got)
	}
	jobs(a).drain()
	if got := screen.LoadThemes(a.dataDir); got.DarkThemeID != "juniper" || got.Appearance != screen.AppearanceLight {
		t.Errorf("themes.json 存的是 %+v", got)
	}
	assertCleanReactivity(t, tt.Tester)
}

func newDarkTheme(t *testing.T, tt *appTester) {
	t.Helper()
	tap(t, tt, "深色模式：蔚藍漂流", "新增深色主題")
}

func retype(t *testing.T, tt *appTester, field, text string) {
	t.Helper()
	tt.Advance(settleTime)
	if err := tt.Focus(field); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type(text)
	tt.Frame()
}

func TestANewThemeCopiesTheThemeInUseAndAppliesOnlyAfterTheCheck(t *testing.T) {
	a, tt := themeApp(t)
	newDarkTheme(t, tt)
	wantTexts(t, tt, "新增主題", "蔚藍漂流 副本", "名稱", "貼上主題", "複製主題", "顏色", "子類別色票", "次要文字", "色票 10")
	retype(t, tt, "次要文字的色碼", "33444a")
	wantTexts(t, tt, "在背景上的對比 1.80:1，低於 4.5:1")
	if got := a.shell.look.Peek().dark.TextMuted; got != s.Hex("#82959b") {
		t.Fatalf("按 ✓ 之前次要文字已經換成 %v", got)
	}
	tap(t, tt, "儲存並套用")
	jobs(a).drain()
	st := screen.LoadThemes(a.dataDir)
	if len(st.CustomThemes) != 1 || st.DarkThemeID != st.CustomThemes[0].ID || st.CustomThemes[0].Name != "蔚藍漂流 副本" {
		t.Fatalf("themes.json 存的是 %+v", st)
	}
	if got := a.shell.look.Peek().dark.TextMuted; got != s.Hex("#33444a") {
		t.Errorf("存檔後次要文字是 %v，要 #33444a", got)
	}
	wantTexts(t, tt, "深色主題", "自訂")
	if _, ok := tt.Find("蔚藍漂流 副本，使用中"); !ok {
		t.Errorf("選單沒有標出使用中的新主題：%q", tt.Texts())
	}
	assertCleanReactivity(t, tt.Tester)
}

func TestTheSystemColorPickerSetsAColorWithoutAlpha(t *testing.T) {
	a, tt := themeApp(t)
	a.platform.(*fakePlatform).picked = "#FF8800"
	newDarkTheme(t, tt)
	tap(t, tt, "主色，打開顏色選擇器")
	jobs(a).drain()
	tt.Frame()
	if got := fieldValue(t, tt, "主色的色碼"); got != "FF8800" {
		t.Errorf("主色的色碼框是 %q，要 FF8800", got)
	}
}

func TestLeavingAnEditedThemeAsksBeforeDiscarding(t *testing.T) {
	a, tt := themeApp(t)
	newDarkTheme(t, tt)
	tap(t, tt, "返回")
	tt.Advance(settleTime)
	if _, ok := tt.Find("儲存並套用"); ok {
		t.Fatal("沒有修改的主題按返回後沒有關掉")
	}
	tap(t, tt, "新增深色主題")
	retype(t, tt, "背景的色碼", "000000")
	tap(t, tt, "返回")
	wantTexts(t, tt, "放棄修改？")
	tap(t, tt, "放棄")
	tt.Advance(settleTime)
	if _, ok := tt.Find("儲存並套用"); ok || tt.HasText("自訂") {
		t.Errorf("放棄後還在編輯，或多了自訂主題：%q", tt.Texts())
	}
	jobs(a).drain()
	if st := screen.LoadThemes(a.dataDir); len(st.CustomThemes) != 0 {
		t.Errorf("放棄後 themes.json 有自訂主題 %+v", st.CustomThemes)
	}
}

func TestSwipingBackFromAnEditedThemeAsksAndKeepsThePageOnCancel(t *testing.T) {
	_, tt := themeApp(t)
	newDarkTheme(t, tt)
	retype(t, tt, "背景的色碼", "000000")
	tt.Advance(settleTime)
	before, _ := tt.Find("背景的色碼")
	tt.FingerDown(ui.Point{X: 5, Y: 400})
	tt.FingerMove(ui.Point{X: 105, Y: 400})
	tt.FingerMove(ui.Point{X: 300, Y: 400})
	tt.FingerUp(ui.Point{X: 300, Y: 400})
	tt.Advance(settleTime)
	wantTexts(t, tt, "放棄修改？")
	tap(t, tt, "取消")
	tt.Advance(settleTime)
	after, ok := tt.Find("背景的色碼")
	if !ok || after.X != before.X {
		t.Errorf("取消後編輯頁在 %v（%v），要回到 %v", after.X, ok, before.X)
	}
}

func TestANewCustomCardFadesInButAnEditedOneStays(t *testing.T) {
	enableMotion(t)
	_, tt := themeApp(t)
	newDarkTheme(t, tt)
	click(t, tt, "儲存並套用")
	tt.Advance(motion("slide-out").duration)
	tt.Frame()
	r, ok := tt.Find("蔚藍漂流 副本，使用中")
	if !ok {
		t.Fatalf("沒有新的主題卡：%q", tt.Texts())
	}
	if r.W >= themeCardW {
		t.Errorf("新的主題卡沒有進場動畫：存檔後 300 ms 寬 %v", r.W)
	}
	tt.Advance(settleTime)
	tap(t, tt, "編輯「蔚藍漂流 副本」")
	retype(t, tt, "主色的色碼", "ff8800")
	click(t, tt, "儲存並套用")
	tt.Advance(motion("slide-out").duration)
	tt.Frame()
	if r, ok := tt.Find("蔚藍漂流 副本，使用中"); !ok || r.W != themeCardW {
		t.Errorf("編輯後的主題卡寬 %v（%v），要停在 %d 不播進場動畫", r.W, ok, themeCardW)
	}
}

func TestDeletingTheThemeInUseFallsBackToTheDefault(t *testing.T) {
	a, tt := themeApp(t)
	newDarkTheme(t, tt)
	tap(t, tt, "儲存並套用", "編輯「蔚藍漂流 副本」")
	wantTexts(t, tt, "編輯主題")
	tap(t, tt, "刪除主題")
	wantTexts(t, tt, "刪除「蔚藍漂流 副本」？")
	tap(t, tt, "刪除")
	tt.Advance(settleTime)
	wantTexts(t, tt, "已刪除「蔚藍漂流 副本」")
	jobs(a).drain()
	if st := screen.LoadThemes(a.dataDir); len(st.CustomThemes) != 0 || st.DarkThemeID != "default-dark" {
		t.Errorf("刪除後 themes.json 存的是 %+v", st)
	}
	if _, ok := tt.Find("蔚藍漂流，使用中"); !ok {
		t.Errorf("刪除後沒有換回預設主題：%q", tt.Texts())
	}
}

func TestThemeTextCopiesAndPastesThroughTheClipboard(t *testing.T) {
	a, tt := themeApp(t)
	p := a.platform.(*fakePlatform)
	newDarkTheme(t, tt)
	tap(t, tt, "複製主題")
	wantTexts(t, tt, "已複製主題")
	if lines := strings.Split(strings.TrimRight(p.clipboard, "\n"), "\n"); len(lines) != 20 || lines[0] != "background = #0b161a" {
		t.Errorf("複製的文字是\n%s", p.clipboard)
	}
	midnight := screen.ExportThemeText(screen.BuiltinThemes()[7])
	p.clipboard = strings.Replace(midnight, "income = #8ec899", "income = #8ec89", 1)
	tap(t, tt, "貼上主題")
	if got := fieldValue(t, tt, "主題的文字"); got != p.clipboard {
		t.Fatalf("貼上頁的文字是 %q，要剪貼簿的內容", got)
	}
	tap(t, tt, "套用")
	wantTexts(t, tt, "第 9 行：income 的色碼要是 #rrggbb")
	tap(t, tt, "返回")
	tt.Advance(settleTime)
	if got := fieldValue(t, tt, "背景的色碼"); got != "0B161A" {
		t.Errorf("錯誤的文字改了背景：%s", got)
	}
	p.clipboard = midnight
	tap(t, tt, "貼上主題", "套用")
	tt.Advance(settleTime)
	if got := fieldValue(t, tt, "背景的色碼"); got != "0D1321" || tt.HasText("第 9 行") {
		t.Errorf("貼上午夜藍後背景是 %s：%q", got, tt.Texts())
	}
	if got := fieldValue(t, tt, "色票 1 的色碼"); got != "BD8C6B" {
		t.Errorf("貼上後色票 1 的色碼框是 %q", got)
	}
	if _, ok := tt.Find("主題的文字"); ok {
		t.Error("套用後貼上頁還開著")
	}
}

func fieldValue(t *testing.T, tt *appTester, name string) string {
	t.Helper()
	info, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("找不到 %s", name)
	}
	return info.Value
}
