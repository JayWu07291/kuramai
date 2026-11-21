import presets from "./palette-presets.json";

export type Mode = "light" | "dark" | "system";
export type Scheme = "light" | "dark";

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

type PresetPalette = Record<
  | "background" | "foreground" | "card" | "secondary" | "muted-foreground" | "primary" | "primary-foreground"
  | "accent" | "border" | "rule" | "expense" | "income" | "overlay",
  string
>;

export type Preset = { id: string; name: string; light?: PresetPalette; dark: PresetPalette };

export const PRESETS: Preset[] = presets;

export type Overrides = Partial<Record<ColorKey, string>>;

export type ThemeSettings = {
  mode: Mode;
  preset: string;
  overrides: Record<Scheme, Overrides>;
};

export const DEFAULT_SETTINGS: ThemeSettings = { mode: "system", preset: PRESETS[0].id, overrides: { light: {}, dark: {} } };

export const presetOf = (id: string) => PRESETS.find((p) => p.id === id) ?? PRESETS[0];

export function schemeOf(settings: ThemeSettings, systemDark: boolean): Scheme {
  if (!presetOf(settings.preset).light) return "dark";
  return settings.mode === "system" ? (systemDark ? "dark" : "light") : settings.mode;
}

export const paletteOf = (preset: Preset, scheme: Scheme) => preset[scheme] ?? preset.dark;

export function baseColors(presetId: string, scheme: Scheme): Record<ColorKey, string> {
  const p = paletteOf(presetOf(presetId), scheme);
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

const mix = (color: string, percent: number, other: string) => `color-mix(in oklab, ${color} ${percent}%, ${other})`;

export function resolve(settings: ThemeSettings, systemDark: boolean) {
  const scheme = schemeOf(settings, systemDark);
  const p = paletteOf(presetOf(settings.preset), scheme);
  const o = settings.overrides[scheme];
  const c = { ...baseColors(settings.preset, scheme), ...o };
  const panel = o.surface ? mix(c.surface, 90, c.foreground) : p.secondary;

  const vars: Record<string, string> = {
    background: c.background,
    foreground: c.foreground,
    card: c.surface,
    "card-foreground": c.foreground,
    popover: c.background,
    "popover-foreground": c.foreground,
    primary: c.accent,
    "primary-foreground": o.accent ? c.background : p["primary-foreground"],
    secondary: panel,
    "secondary-foreground": c.foreground,
    muted: panel,
    "muted-foreground": c.mutedForeground,
    accent: o.accent ? mix(c.accent, 15, c.background) : p.accent,
    "accent-foreground": c.accent,
    destructive: c.expense,
    border: c.border,
    input: c.border,
    ring: c.accent,
    overlay: p.overlay,
    expense: c.expense,
    income: c.income,
    rule: o.border ? mix(c.border, 75, c.foreground) : p.rule,
  };
  return { scheme, vars, themeColor: c.background };
}

export const BOOT_KEY = "ledger.paletteBoot";

export function bootSnapshot(settings: ThemeSettings) {
  return { systemLight: resolve(settings, false), systemDark: resolve(settings, true) };
}

export function withOverride(settings: ThemeSettings, scheme: Scheme, key: ColorKey, value: string | null): ThemeSettings {
  const { [key]: _, ...rest } = settings.overrides[scheme];
  const next = value === null ? rest : { ...rest, [key]: value };
  return { ...settings, overrides: { ...settings.overrides, [scheme]: next } };
}

export function withoutOverrides(settings: ThemeSettings): ThemeSettings {
  return { ...settings, overrides: { light: {}, dark: {} } };
}

export function normalizeHex(input: string): string | null {
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(input.trim());
  if (!m) return null;
  const hex = m[1].length === 3 ? [...m[1]].map((d) => d + d).join("") : m[1];
  return `#${hex.toLowerCase()}`;
}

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
