package screen

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

func newThemeState(themes ThemeStore) ThemeState {
	return ThemeState{
		Themes:     ui.NewSignalFunc(themes, nil),
		ThemeDraft: ui.NewSignal[*ThemeDraft](nil),
		open:       ui.NewSignal(false),
		picker:     ui.NewSignal(""),
	}
}

func (a *App) OpenThemes() { a.ThemeState.open.Set(true) }

func (a *App) CloseThemes() {
	a.ThemeState.open.Set(false)
	a.CloseThemePicker()
}

func (a *App) ThemesOpen() bool { return a.ThemeState.open.Get() }

func (a *App) SetAppearance(m AppearanceMode) {
	st := a.ThemeState.Themes.Peek()
	st.Appearance = m
	a.ThemeState.Themes.Set(st)
}

func modeOf(dark bool) string {
	if dark {
		return string(AppearanceDark)
	}
	return string(AppearanceLight)
}

func (a *App) OpenThemePicker(dark bool) { a.ThemeState.picker.Set(modeOf(dark)) }

func (a *App) CloseThemePicker() {
	a.ThemeState.picker.Set("")
	a.ThemeState.ThemeDraft.Set(nil)
}

func (a *App) ThemePicker() string { return a.ThemeState.picker.Get() }

func (a *App) ThemeChoices(mode, group string) []Theme {
	return slices.DeleteFunc(a.ThemeState.Themes.Get().Themes(), func(t Theme) bool { return t.Mode != mode || t.Group != group })
}

func indexOfTheme(list []Theme, id string) int {
	return slices.IndexFunc(list, func(t Theme) bool { return t.ID == id })
}

func (s ThemeStore) find(id string) (Theme, bool) {
	all := s.Themes()
	if i := indexOfTheme(all, id); i >= 0 {
		return all[i], true
	}
	return Theme{}, false
}

func (a *App) ThemePicked(id string) bool {
	st := a.ThemeState.Themes.Get()
	t, ok := st.find(id)
	return ok && st.Active(t.Dark()).ID == id
}

func (a *App) PickTheme(id string) {
	st := a.ThemeState.Themes.Peek()
	if t, ok := st.find(id); ok {
		a.ThemeState.Themes.Set(st.choose(t))
	}
}

type ThemeDraft struct {
	ID         string
	Mode       string
	Name       *ui.Signal[string]
	Colors     *ui.Signal[map[string]string]
	Swatches   *ui.Signal[[10]string]
	PasteError *ui.Signal[string]
	start      Theme
}

func newThemeDraft(t Theme, id, name string) *ThemeDraft {
	t.ID, t.Name, t.Group = id, name, GroupCustom
	t.Colors = maps.Clone(t.Colors)
	return &ThemeDraft{
		ID: id, Mode: t.Mode, start: t,
		Name:       ui.NewSignal(name),
		Colors:     ui.NewSignalFunc(maps.Clone(t.Colors), maps.Equal),
		Swatches:   ui.NewSignal(t.Swatches),
		PasteError: ui.NewSignal(""),
	}
}

func (d *ThemeDraft) Editing() bool { return d.ID != "" }

func (d *ThemeDraft) Title() string {
	if d.Editing() {
		return "編輯主題"
	}
	return "新增主題"
}

func (d *ThemeDraft) Theme() Theme {
	return Theme{ID: d.ID, Name: strings.TrimSpace(d.Name.Get()), Mode: d.Mode, Group: GroupCustom, Colors: d.Colors.Get(), Swatches: d.Swatches.Get()}
}

func swatchIndex(key string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(key, "swatch-"))
	if !strings.HasPrefix(key, "swatch-") || err != nil || n < 1 || n > 10 {
		return 0, false
	}
	return n - 1, true
}

func (d *ThemeDraft) Color(key string) string {
	if i, ok := swatchIndex(key); ok {
		return d.Swatches.Get()[i]
	}
	return d.Colors.Get()[key]
}

func (d *ThemeDraft) SetColor(key, hex string) bool {
	if !hexColor.MatchString(hex) {
		return false
	}
	hex = strings.ToLower(hex)
	if i, ok := swatchIndex(key); ok {
		sw := d.Swatches.Peek()
		sw[i] = hex
		d.Swatches.Set(sw)
		d.PasteError.Set("")
		return true
	}
	if !slices.Contains(ThemeColorKeys[:], key) {
		return false
	}
	c := maps.Clone(d.Colors.Peek())
	c[key] = hex
	d.Colors.Set(c)
	d.PasteError.Set("")
	return true
}

func (d *ThemeDraft) Dirty() bool {
	return d.Name.Get() != d.start.Name || !maps.Equal(d.Colors.Get(), d.start.Colors) || d.Swatches.Get() != d.start.Swatches
}

func (d *ThemeDraft) Label() string { return cmp.Or(strings.TrimSpace(d.Name.Get()), d.start.Name) }

func (d *ThemeDraft) CanSave() bool { return strings.TrimSpace(d.Name.Get()) != "" }

func (d *ThemeDraft) Warnings() map[string]string {
	out := map[string]string{}
	for _, w := range contrastIssues(d.Theme()) {
		if out[w.key] == "" {
			out[w.key] = w.detail
		}
	}
	return out
}

func (a *App) themeNameCopy(name string) string {
	taken := map[string]bool{}
	for _, t := range a.ThemeState.Themes.Peek().Themes() {
		taken[t.Name] = true
	}
	out := name + " 副本"
	for n := 2; taken[out]; n++ {
		out = fmt.Sprintf("%s 副本 %d", name, n)
	}
	return out
}

func (a *App) NewTheme() {
	from := a.ThemeState.Themes.Peek().Active(a.ThemeState.picker.Peek() == string(AppearanceDark))
	a.ThemeState.ThemeDraft.Set(newThemeDraft(from, "", a.themeNameCopy(from.Name)))
}

func (a *App) EditTheme(id string) {
	i := indexOfTheme(a.ThemeState.Themes.Peek().CustomThemes, id)
	if i < 0 {
		return
	}
	t := a.ThemeState.Themes.Peek().CustomThemes[i]
	a.ThemeState.ThemeDraft.Set(newThemeDraft(t, t.ID, t.Name))
}

func (a *App) CloseThemeDraft() { a.ThemeState.ThemeDraft.Set(nil) }

func (s ThemeStore) newCustomID() string {
	for n := 1; ; n++ {
		id := "custom-" + strconv.Itoa(n)
		if indexOfTheme(s.CustomThemes, id) < 0 {
			return id
		}
	}
}

func (s ThemeStore) choose(t Theme) ThemeStore {
	if t.Dark() {
		s.DarkThemeID = t.ID
	} else {
		s.LightThemeID = t.ID
	}
	return s
}

func (a *App) SaveThemeDraft() bool {
	d := a.ThemeState.ThemeDraft.Peek()
	if d == nil || !ui.Untrack(d.CanSave) {
		return false
	}
	st := a.ThemeState.Themes.Peek()
	t := ui.Untrack(d.Theme)
	t.Colors = maps.Clone(t.Colors)
	custom := slices.Clone(st.CustomThemes)
	if i := indexOfTheme(custom, t.ID); d.Editing() && i >= 0 {
		custom[i] = t
	} else {
		t.ID = st.newCustomID()
		custom = append(custom, t)
	}
	st.CustomThemes = custom
	a.ThemeState.Themes.Set(st.choose(t))
	a.ThemeState.ThemeDraft.Set(nil)
	return true
}

func (d *ThemeDraft) Paste(raw string) bool {
	colors, swatches, line, err := ParseThemeText(raw)
	if err != nil {
		d.PasteError.Set(fmt.Sprintf("第 %d 行：%v", line, err))
		return false
	}
	d.Colors.Set(colors)
	d.Swatches.Set(swatches)
	d.PasteError.Set("")
	return true
}

func (d *ThemeDraft) Text() string { return ExportThemeText(ui.Untrack(d.Theme)) }

func (a *App) DeleteTheme(id string) {
	st := a.ThemeState.Themes.Peek()
	if indexOfTheme(st.CustomThemes, id) < 0 {
		return
	}
	st.CustomThemes = slices.DeleteFunc(slices.Clone(st.CustomThemes), func(t Theme) bool { return t.ID == id })
	if st.DarkThemeID == id {
		st.DarkThemeID = defaultDarkID
	}
	if st.LightThemeID == id {
		st.LightThemeID = defaultLightID
	}
	a.ThemeState.Themes.Set(st)
	if d := a.ThemeState.ThemeDraft.Peek(); d != nil && d.ID == id {
		a.ThemeState.ThemeDraft.Set(nil)
	}
}
