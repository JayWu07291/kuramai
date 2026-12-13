package screen

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/internal/atomicfile"
)

const themesFile = "themes.json"

type AppearanceMode string

const (
	AppearanceSystem AppearanceMode = "system"
	AppearanceLight  AppearanceMode = "light"
	AppearanceDark   AppearanceMode = "dark"
)

const (
	groupDefault = "default"
	groupBuiltin = "builtin"
	GroupCustom  = "custom"

	defaultDarkID  = "default-dark"
	defaultLightID = "default-light"
)

type Theme struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Mode     string            `json:"mode"`
	Group    string            `json:"group"`
	Colors   map[string]string `json:"colors"`
	Swatches [10]string        `json:"swatches"`
}

func ThemeColorName(key string) string { return themeColorNames[key] }

func (t Theme) Dark() bool { return t.Mode == string(AppearanceDark) }

type ThemeStore struct {
	Appearance   AppearanceMode `json:"appearance"`
	LightThemeID string         `json:"light_theme_id"`
	DarkThemeID  string         `json:"dark_theme_id"`
	CustomThemes []Theme        `json:"custom_themes"`
}

type DerivedColors struct {
	Raised                string
	ButtonPrimaryDisabled string
	ButtonPrimaryDisText  string
	Quiet                 string
	PressedSurface        string
	PressedRaised         string
}

var ThemeColorKeys = [10]string{"background", "surface", "border", "text", "text-muted", "accent", "accent-text", "expense", "income", "danger"}

var themeColorNames = map[string]string{
	"background": "背景", "surface": "表面", "border": "分隔線", "text": "文字", "text-muted": "次要文字",
	"accent": "主色", "accent-text": "主色上的文字", "expense": "支出", "income": "收入", "danger": "錯誤",
}

var (
	defaultDarkSwatches  = [10]string{"#e6a078", "#d99cc8", "#af98e1", "#62abe7", "#5ac7c8", "#68c7b0", "#76c598", "#dfb76f", "#e88081", "#98acb3"}
	defaultLightSwatches = [10]string{"#976a4e", "#ab5b79", "#8267ad", "#52779f", "#477c8a", "#417e78", "#428060", "#5d7d41", "#a76256", "#7b7367"}
	darkSwatches         = [10]string{"#bd8c6b", "#bf8596", "#9f8ec0", "#799bc6", "#60a3b8", "#5da7a2", "#72a684", "#8ea16d", "#c2877d", "#a29784"}
	lightSwatches        = [10]string{"#a67351", "#a86c7e", "#8775a9", "#5f82b0", "#428ba1", "#3d908b", "#578f6b", "#758953", "#ab6e64", "#887f70"}
)

func BuiltinThemes() []Theme {
	return []Theme{
		{ID: defaultDarkID, Name: "蔚藍漂流", Mode: "dark", Group: groupDefault, Colors: map[string]string{"background": "#0b161a", "surface": "#19272c", "border": "#39464b", "text": "#cad9de", "text-muted": "#82959b", "accent": "#47bbdf", "accent-text": "#070e11", "expense": "#e88081", "income": "#76c598", "danger": "#fd9b9b"}, Swatches: defaultDarkSwatches},
		{ID: defaultLightID, Name: "藍調", Mode: "light", Group: groupDefault, Colors: map[string]string{"background": "#ffffff", "surface": "#f5f5f7", "border": "#e3e3e6", "text": "#181818", "text-muted": "#6a6a6a", "accent": "#0178a9", "accent-text": "#ffffff", "expense": "#b94642", "income": "#267543", "danger": "#d70015"}, Swatches: defaultLightSwatches},
		{ID: "lantiao-dark", Name: "藍調", Mode: "dark", Group: groupBuiltin, Colors: map[string]string{"background": "#0d1a22", "surface": "#213039", "border": "#32424c", "text": "#d3e2eb", "text-muted": "#8e9fab", "accent": "#4cd2e2", "accent-text": "#040c12", "expense": "#cd8e93", "income": "#8dd09f", "danger": "#ed838f"}, Swatches: darkSwatches},
		{ID: "juniper", Name: "墨竹", Mode: "dark", Group: groupBuiltin, Colors: map[string]string{"background": "#0c1612", "surface": "#1a2620", "border": "#2c3933", "text": "#d5e2db", "text-muted": "#93a39b", "accent": "#7ad4a5", "accent-text": "#0e1914", "expense": "#dc999e", "income": "#8ec899", "danger": "#eb817f"}, Swatches: darkSwatches},
		{ID: "amber", Name: "琥珀夜", Mode: "dark", Group: groupBuiltin, Colors: map[string]string{"background": "#19120c", "surface": "#29211a", "border": "#3c342c", "text": "#e5dcd4", "text-muted": "#a79c92", "accent": "#f5b75b", "accent-text": "#1b150e", "expense": "#dc999e", "income": "#8ec899", "danger": "#eb817f"}, Swatches: darkSwatches},
		{ID: "wisteria", Name: "紫藤", Mode: "dark", Group: groupBuiltin, Colors: map[string]string{"background": "#15121b", "surface": "#24212b", "border": "#37333e", "text": "#dfdce7", "text-muted": "#a09caa", "accent": "#dda7ea", "accent-text": "#17141d", "expense": "#dc999e", "income": "#8ec899", "danger": "#eb817f"}, Swatches: darkSwatches},
		{ID: "graphite", Name: "石墨", Mode: "dark", Group: groupBuiltin, Colors: map[string]string{"background": "#121416", "surface": "#202326", "border": "#333639", "text": "#dbdee1", "text-muted": "#9b9fa3", "accent": "#66d5ba", "accent-text": "#141619", "expense": "#dc999e", "income": "#8ec899", "danger": "#eb817f"}, Swatches: darkSwatches},
		{ID: "midnight", Name: "午夜藍", Mode: "dark", Group: groupBuiltin, Colors: map[string]string{"background": "#0d1321", "surface": "#1b2333", "border": "#2d3547", "text": "#d5def1", "text-muted": "#949fb6", "accent": "#91c1ff", "accent-text": "#0f1624", "expense": "#dc999e", "income": "#8ec899", "danger": "#eb817f"}, Swatches: darkSwatches},
		{ID: "terracotta", Name: "赤陶夜", Mode: "dark", Group: groupBuiltin, Colors: map[string]string{"background": "#1a110e", "surface": "#2b201c", "border": "#3e332f", "text": "#e7dbd7", "text-muted": "#aa9b96", "accent": "#f1a366", "accent-text": "#1d1411", "expense": "#dc999e", "income": "#8ec899", "danger": "#eb817f"}, Swatches: darkSwatches},
		{ID: "paper", Name: "宣紙", Mode: "light", Group: groupBuiltin, Colors: map[string]string{"background": "#fdfaf3", "surface": "#f3eee3", "border": "#e1dacd", "text": "#241f13", "text-muted": "#706858", "accent": "#4b6ab3", "accent-text": "#fefbf7", "expense": "#a74541", "income": "#317a45", "danger": "#c52c2a"}, Swatches: lightSwatches},
		{ID: "sky", Name: "晴空", Mode: "light", Group: groupBuiltin, Colors: map[string]string{"background": "#f6fbfe", "surface": "#e7f0f5", "border": "#d2dce3", "text": "#182126", "text-muted": "#5f6b73", "accent": "#0071b3", "accent-text": "#f9fcff", "expense": "#a74541", "income": "#317a45", "danger": "#c52c2a"}, Swatches: lightSwatches},
		{ID: "tundra", Name: "苔原", Mode: "light", Group: groupBuiltin, Colors: map[string]string{"background": "#f7fbf7", "surface": "#eaf1ea", "border": "#d5ddd5", "text": "#1a211a", "text-muted": "#626c62", "accent": "#267b4c", "accent-text": "#fafdfa", "expense": "#a74541", "income": "#317a45", "danger": "#c52c2a"}, Swatches: lightSwatches},
		{ID: "lilac", Name: "薄霧紫", Mode: "light", Group: groupBuiltin, Colors: map[string]string{"background": "#faf9ff", "surface": "#efedf6", "border": "#dbd9e4", "text": "#201e27", "text-muted": "#696773", "accent": "#775cb8", "accent-text": "#fcfbff", "expense": "#a74541", "income": "#317a45", "danger": "#c52c2a"}, Swatches: lightSwatches},
	}
}

func DefaultThemeStore() ThemeStore {
	return ThemeStore{Appearance: AppearanceSystem, LightThemeID: defaultLightID, DarkThemeID: defaultDarkID}
}

func LoadThemes(dir string) ThemeStore {
	data, err := os.ReadFile(filepath.Join(dir, themesFile))
	if err != nil {
		return DefaultThemeStore()
	}
	var s ThemeStore
	if json.Unmarshal(data, &s) != nil {
		return DefaultThemeStore()
	}
	return s.valid()
}

func (s ThemeStore) valid() ThemeStore {
	d := DefaultThemeStore()
	if !slices.Contains([]AppearanceMode{AppearanceSystem, AppearanceLight, AppearanceDark}, s.Appearance) {
		s.Appearance = d.Appearance
	}
	s.LightThemeID = cmp.Or(s.LightThemeID, d.LightThemeID)
	s.DarkThemeID = cmp.Or(s.DarkThemeID, d.DarkThemeID)
	s.CustomThemes = slices.DeleteFunc(s.CustomThemes, func(t Theme) bool { return !wellFormed(t) })
	for i := range s.CustomThemes {
		s.CustomThemes[i].Group = GroupCustom
	}
	return s
}

func wellFormed(t Theme) bool {
	if t.ID == "" || (t.Mode != string(AppearanceLight) && t.Mode != string(AppearanceDark)) {
		return false
	}
	for _, k := range ThemeColorKeys {
		if !hexColor.MatchString(t.Colors[k]) {
			return false
		}
	}
	for _, c := range t.Swatches {
		if !hexColor.MatchString(c) {
			return false
		}
	}
	return true
}

func (s ThemeStore) Save(dir string) error {
	if dir == "" {
		return errors.New("這台裝置沒有存放主題的資料夾")
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dir, themesFile), data)
}

func (s ThemeStore) Themes() []Theme {
	return append(BuiltinThemes(), s.CustomThemes...)
}

func (s ThemeStore) Active(dark bool) Theme {
	id, fallback := s.LightThemeID, defaultLightID
	if dark {
		id, fallback = s.DarkThemeID, defaultDarkID
	}
	all := s.Themes()
	if i := slices.IndexFunc(all, func(t Theme) bool { return t.ID == id }); i >= 0 {
		return all[i]
	}
	i := slices.IndexFunc(all, func(t Theme) bool { return t.ID == fallback })
	return all[i]
}

func DeriveColors(t Theme) DerivedColors {
	surface, text := t.Colors["surface"], t.Colors["text"]
	raised := mixHex(surface, text, 0.14)
	if t.ID == defaultLightID {
		raised = "#ffffff"
	}
	quiet := "#7a869d"
	if t.Dark() {
		quiet = "#9aa4b8"
	}
	return DerivedColors{
		Raised:                raised,
		ButtonPrimaryDisabled: mixHex(surface, t.Colors["accent"], 0.30),
		ButtonPrimaryDisText:  mixHex(surface, text, 0.45),
		Quiet:                 quiet,
		PressedSurface:        mixHex(surface, text, 0.14),
		PressedRaised:         mixHex(raised, text, 0.14),
	}
}

func mixHex(base, target string, p float64) string {
	b, t := rgbOf(base), rgbOf(target)
	var out [3]uint8
	for i := range out {
		out[i] = uint8(math.Round((1-p)*float64(b[i]) + p*float64(t[i])))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func rgbOf(hex string) [3]uint8 {
	var out [3]uint8
	for i := range out {
		v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#")[2*i:2*i+2], 16, 8)
		out[i] = uint8(v)
	}
	return out
}

func swatchKey(i int) string { return fmt.Sprintf("swatch-%d", i+1) }

func ThemeTextKeys() [20]string {
	var keys [20]string
	copy(keys[:], ThemeColorKeys[:])
	for i := range 10 {
		keys[len(ThemeColorKeys)+i] = swatchKey(i)
	}
	return keys
}

func ExportThemeText(t Theme) string {
	var b strings.Builder
	for _, k := range ThemeColorKeys {
		fmt.Fprintf(&b, "%s = %s\n", k, strings.ToLower(t.Colors[k]))
	}
	for i, c := range t.Swatches {
		fmt.Fprintf(&b, "%s = %s\n", swatchKey(i), strings.ToLower(c))
	}
	return b.String()
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func ParseThemeText(raw string) (colors map[string]string, swatches [10]string, errLine int, err error) {
	keys := ThemeTextKeys()
	slot := map[string]int{}
	for i, k := range keys {
		slot[k] = i
	}
	var values [len(keys)]string
	raw = strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
	lines := strings.Split(raw, "\n")
	for n, line := range lines {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		at, known := slot[key]
		switch {
		case !ok:
			return nil, swatches, n + 1, errors.New("每一行要寫成 key = #rrggbb")
		case !known:
			return nil, swatches, n + 1, fmt.Errorf("不認得 %s", key)
		case values[at] != "":
			return nil, swatches, n + 1, fmt.Errorf("%s 重複了", key)
		case !hexColor.MatchString(value):
			return nil, swatches, n + 1, fmt.Errorf("%s 的色碼要是 #rrggbb", key)
		}
		values[at] = strings.ToLower(value)
	}
	for i, v := range values {
		if v == "" {
			return nil, swatches, len(lines) + 1, fmt.Errorf("缺少 %s", keys[i])
		}
	}
	colors = map[string]string{}
	for i, k := range ThemeColorKeys {
		colors[k] = values[i]
	}
	copy(swatches[:], values[len(ThemeColorKeys):])
	return colors, swatches, 0, nil
}

const (
	textContrast   = 4.5
	swatchContrast = 3.0
)

var textPairs = [][2]string{
	{"text", "background"}, {"text", "surface"},
	{"text-muted", "background"}, {"text-muted", "surface"},
	{"expense", "background"}, {"expense", "surface"},
	{"income", "background"}, {"income", "surface"},
	{"danger", "background"}, {"danger", "surface"},
	{"accent", "background"}, {"accent", "surface"}, {"accent-text", "accent"},
}

type contrastIssue struct {
	key, subject, detail string
}

func contrastIssues(t Theme) []contrastIssue {
	var out []contrastIssue
	for _, p := range textPairs {
		if r := contrast(t.Colors[p[0]], t.Colors[p[1]]); r < textContrast {
			out = append(out, contrastIssue{p[0], themeColorNames[p[0]], fmt.Sprintf("在%s上的對比 %.2f:1，低於 4.5:1", themeColorNames[p[1]], floor2(r))})
		}
	}
	for i, c := range t.Swatches {
		for _, bg := range []string{"background", "surface"} {
			if r := contrast(c, t.Colors[bg]); r < swatchContrast {
				out = append(out, contrastIssue{swatchKey(i), fmt.Sprintf("色票 %d ", i+1), fmt.Sprintf("在%s上的對比 %.2f:1，低於 3:1", themeColorNames[bg], floor2(r))})
			}
		}
	}
	return out
}

func ContrastWarnings(t Theme) []string {
	var out []string
	for _, w := range contrastIssues(t) {
		out = append(out, w.subject+w.detail)
	}
	return out
}

func floor2(r float64) float64 { return math.Floor(r*100) / 100 }

func contrast(a, b string) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func luminance(hex string) float64 {
	rgb := rgbOf(hex)
	var lin [3]float64
	for i, v := range rgb {
		c := float64(v) / 255
		if c <= 0.04045 {
			lin[i] = c / 12.92
		} else {
			lin[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*lin[0] + 0.7152*lin[1] + 0.0722*lin[2]
}
