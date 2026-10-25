// 配色：預設主題 + 使用者的自訂顏色 + 深淺色模式 → 實際套用的主題變數。
// 這裡只做計算，不碰 DOM 和 localStorage（那些在 palette-store.ts）。
// 預設主題的色碼放在 palette-presets.json：程式碼裡不寫死色碼（web/README.md），帳本紙要和 styles.css 一致。
import presets from "./palette-presets.json";

export type Mode = "light" | "dark" | "system";
export type Scheme = "light" | "dark";

/** 使用者可以自訂的八種顏色。 */
export const COLOR_KEYS = [
  "background", "surface", "foreground", "mutedForeground", "border", "accent", "expense", "income",
] as const;
export type ColorKey = (typeof COLOR_KEYS)[number];

export const COLOR_LABELS: Record<ColorKey, string> = {
  background: "背景",
  surface: "表面",
  foreground: "主要文字",
  mutedForeground: "次要文字",
  border: "邊框",
  accent: "強調色",
  expense: "支出",
  income: "收入",
};

/** 預設主題的一組顏色，key 是 styles.css 的變數名稱（不含 --）。其他變數由這幾個推出來。 */
type PresetPalette = Record<
  | "background" | "foreground" | "card" | "secondary" | "muted-foreground" | "primary" | "primary-foreground"
  | "accent" | "border" | "rule" | "expense" | "income" | "overlay",
  string
>;

export type Preset = { id: string; name: string; light?: PresetPalette; dark: PresetPalette };

/** 第一個是預設值。OLED 純黑只有深色。 */
export const PRESETS: Preset[] = presets;

export type Overrides = Partial<Record<ColorKey, string>>;

export type ThemeSettings = {
  mode: Mode;
  preset: string;
  /** 深色和淺色的自訂值分開存，改了深色的背景不影響淺色。 */
  overrides: Record<Scheme, Overrides>;
};

export const DEFAULT_SETTINGS: ThemeSettings = { mode: "system", preset: PRESETS[0].id, overrides: { light: {}, dark: {} } };

const presetOf = (id: string) => PRESETS.find((p) => p.id === id) ?? PRESETS[0];

export function schemeOf(settings: ThemeSettings, systemDark: boolean): Scheme {
  if (!presetOf(settings.preset).light) return "dark";
  return settings.mode === "system" ? (systemDark ? "dark" : "light") : settings.mode;
}

const paletteOf = (id: string, scheme: Scheme) => {
  const preset = presetOf(id);
  return preset[scheme] ?? preset.dark;
};

/** 預設主題裡，每一種可自訂顏色的值；設定頁拿來顯示和重設。 */
export function baseColors(presetId: string, scheme: Scheme): Record<ColorKey, string> {
  const p = paletteOf(presetId, scheme);
  return {
    background: p.background,
    surface: p.card,
    foreground: p.foreground,
    mutedForeground: p["muted-foreground"],
    border: p.border,
    accent: p.primary,
    expense: p.expense,
    income: p.income,
  };
}

/** 跟著別的顏色走的淺色調，用 color-mix 在瀏覽器裡算。 */
const mix = (color: string, percent: number, other: string) => `color-mix(in oklab, ${color} ${percent}%, ${other})`;

/**
 * 實際套用的主題變數（key 不含 --）和 `<meta name="theme-color">` 的顏色。
 * 沒有自訂時和預設主題完全一樣；自訂了某個顏色，跟著它的淺色調（選中的底、面板、格線）才改用推算的。
 */
export function resolve(settings: ThemeSettings, systemDark: boolean) {
  const scheme = schemeOf(settings, systemDark);
  const p = paletteOf(settings.preset, scheme);
  const o = settings.overrides[scheme];
  const c = { ...baseColors(settings.preset, scheme), ...o };

  const vars: Record<string, string> = {
    background: c.background,
    foreground: c.foreground,
    card: c.surface,
    "card-foreground": c.foreground,
    popover: c.background,
    "popover-foreground": c.foreground,
    primary: c.accent,
    // 自訂了強調色時，實心按鈕上的字改用背景色：預設主題裡兩者本來就很接近。
    "primary-foreground": o.accent ? c.background : p["primary-foreground"],
    // 面板（Drawer、記帳頁下方）是略深的紙；自訂了表面時，用表面帶一點墨色，白紙小卡放上去才分得出來。
    secondary: o.surface ? mix(c.surface, 90, c.foreground) : p.secondary,
    "secondary-foreground": c.foreground,
    muted: o.surface ? mix(c.surface, 90, c.foreground) : p.secondary,
    "muted-foreground": c.mutedForeground,
    // 選中狀態的底：強調色淡淡的一層。
    accent: o.accent ? mix(c.accent, 15, c.background) : p.accent,
    "accent-foreground": c.accent,
    destructive: c.expense,
    border: c.border,
    input: c.border,
    ring: c.accent,
    overlay: p.overlay,
    expense: c.expense,
    income: c.income,
    // 較深的格線：邊框再加一點墨色。
    rule: o.border ? mix(c.border, 75, c.foreground) : p.rule,
  };
  return { scheme, vars, themeColor: c.background };
}

/** index.html 裡在第一個畫面之前套用配色的 script 讀的 key。 */
export const BOOT_KEY = "ledger.paletteBoot";

/**
 * 存給 index.html 的 script 用的快照：系統是淺色和深色時各自套用的結果都先算好，
 * 它只要看系統設定挑一組套上，不用知道預設主題、自訂值和模式。
 */
export function bootSnapshot(settings: ThemeSettings) {
  return { systemLight: resolve(settings, false), systemDark: resolve(settings, true) };
}

/** 設定一個自訂顏色；value 是 null 時重設回預設主題的值。不改動傳進來的設定。 */
export function withOverride(settings: ThemeSettings, scheme: Scheme, key: ColorKey, value: string | null): ThemeSettings {
  const { [key]: _, ...rest } = settings.overrides[scheme];
  const next = value === null ? rest : { ...rest, [key]: value };
  return { ...settings, overrides: { ...settings.overrides, [scheme]: next } };
}

/** 把一種模式（深色或淺色）的自訂顏色全部重設。 */
export function withoutOverrides(settings: ThemeSettings, scheme: Scheme): ThemeSettings {
  return { ...settings, overrides: { ...settings.overrides, [scheme]: {} } };
}

/** `#rgb`、`#rrggbb`（可以不加 #）轉成小寫的 `#rrggbb`；不是色碼就回 null。 */
export function normalizeHex(input: string): string | null {
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(input.trim());
  if (!m) return null;
  const hex = m[1].length === 3 ? [...m[1]].map((d) => d + d).join("") : m[1];
  return `#${hex.toLowerCase()}`;
}

/** 讀 localStorage 裡存的設定；壞掉或不認得的部分一律用預設值。 */
export function parseSettings(raw: string | null): ThemeSettings {
  let data: unknown;
  try {
    data = JSON.parse(raw ?? "null");
  } catch {
    return DEFAULT_SETTINGS;
  }
  if (!data || typeof data !== "object") return DEFAULT_SETTINGS;
  const d = data as Record<string, unknown>;
  const overrides = (d.overrides ?? {}) as Record<string, unknown>;
  const pick = (value: unknown): Overrides => {
    if (!value || typeof value !== "object") return {};
    const v = value as Record<string, unknown>;
    return Object.fromEntries(
      COLOR_KEYS.flatMap((k) => {
        const hex = typeof v[k] === "string" ? normalizeHex(v[k]) : null;
        return hex ? [[k, hex]] : [];
      }),
    );
  };
  return {
    mode: d.mode === "light" || d.mode === "dark" || d.mode === "system" ? d.mode : DEFAULT_SETTINGS.mode,
    preset: PRESETS.some((p) => p.id === d.preset) ? (d.preset as string) : DEFAULT_SETTINGS.preset,
    overrides: { light: pick(overrides.light), dark: pick(overrides.dark) },
  };
}
