import { describe, expect, it } from "vitest";
import styles from "./styles.css?raw";
import {
  type ThemeSettings, COLOR_KEYS, DEFAULT_SETTINGS, baseColors, normalizeHex, parseSettings, PRESETS, resolve, schemeOf,
  withOverride, withoutOverrides,
} from "./palette";

const paper = PRESETS.find((p) => p.id === "paper")!;

describe("schemeOf", () => {
  it("uses the chosen mode, or the system setting when following it", () => {
    expect(schemeOf({ ...DEFAULT_SETTINGS, mode: "light" }, true)).toBe("light");
    expect(schemeOf({ ...DEFAULT_SETTINGS, mode: "dark" }, false)).toBe("dark");
    expect(schemeOf({ ...DEFAULT_SETTINGS, mode: "system" }, true)).toBe("dark");
    expect(schemeOf({ ...DEFAULT_SETTINGS, mode: "system" }, false)).toBe("light");
  });

  it("keeps OLED black dark whatever the mode", () => {
    const oled = { ...DEFAULT_SETTINGS, preset: "oled" };
    expect(schemeOf({ ...oled, mode: "light" }, false)).toBe("dark");
    expect(schemeOf({ ...oled, mode: "system" }, false)).toBe("dark");
  });
});

describe("resolve", () => {
  it("defaults to ledger paper following the system", () => {
    expect(DEFAULT_SETTINGS).toMatchObject({ mode: "system", preset: "paper" });
    const light = resolve(DEFAULT_SETTINGS, false);
    expect(light.scheme).toBe("light");
    expect(light.vars.background).toBe("#f7f3ec");
    expect(light.themeColor).toBe("#f7f3ec");
    expect(resolve(DEFAULT_SETTINGS, true).vars.background).toBe("#22201d");
  });

  it("fills in the shadcn/ui aliases from the preset", () => {
    const { vars } = resolve({ ...DEFAULT_SETTINGS, mode: "light" }, false);
    expect(vars).toMatchObject({
      popover: "#f7f3ec",
      "card-foreground": "#1f1c18",
      "popover-foreground": "#1f1c18",
      "secondary-foreground": "#1f1c18",
      muted: "#efe9df",
      "accent-foreground": "#1f3a5f",
      ring: "#1f3a5f",
      input: "#e2d9cb",
      destructive: "#b3412e",
    });
  });

  it("matches the variables in styles.css for ledger paper", () => {
    // styles.css 是還沒套用配色前（和 JavaScript 載入前）的樣子，要和預設主題一樣，不然載入時會閃。
    for (const scheme of ["light", "dark"] as const) {
      const block = new RegExp(`${scheme === "light" ? ":root" : "\\.dark"} \\{([^}]*)\\}`).exec(styles)![1];
      const css = Object.fromEntries([...block.matchAll(/--([\w-]+):\s*([^;]+);/g)].map((m) => [m[1], m[2]]));
      const { vars } = resolve({ ...DEFAULT_SETTINGS, mode: scheme }, false);
      for (const [name, value] of Object.entries(vars)) expect(`${name}: ${css[name]}`).toBe(`${name}: ${value}`);
    }
  });

  it("switches the whole palette with the preset", () => {
    const ocean = PRESETS.find((p) => p.id === "ocean")!;
    const { vars, themeColor } = resolve({ ...DEFAULT_SETTINGS, preset: "ocean", mode: "dark" }, false);
    expect(vars.background).toBe(ocean.dark.background);
    expect(vars.primary).toBe(ocean.dark.primary);
    expect(themeColor).toBe(ocean.dark.background);
  });

  it("gives every preset both schemes, except OLED black which is dark only", () => {
    for (const preset of PRESETS) {
      expect(Object.keys(preset.dark).sort()).toEqual(Object.keys(paper.dark).sort());
      if (preset.id === "oled") expect(preset.light).toBeUndefined();
      else expect(Object.keys(preset.light!).sort()).toEqual(Object.keys(paper.light!).sort());
    }
  });

  it("applies overrides on top of the preset", () => {
    let s: ThemeSettings = { ...DEFAULT_SETTINGS, mode: "light" };
    s = withOverride(s, "light", "background", "#ffffff");
    s = withOverride(s, "light", "expense", "#ff0000");
    s = withOverride(s, "light", "foreground", "#000000");
    const { vars, themeColor } = resolve(s, false);
    expect(vars.background).toBe("#ffffff");
    expect(vars.popover).toBe("#ffffff");
    expect(themeColor).toBe("#ffffff");
    expect(vars.expense).toBe("#ff0000");
    expect(vars.destructive).toBe("#ff0000");
    expect(vars.foreground).toBe("#000000");
    expect(vars["card-foreground"]).toBe("#000000");
    // 沒覆蓋的照預設主題。
    expect(vars.income).toBe(paper.light!.income);
  });

  it("derives the shades that follow an overridden colour", () => {
    let s: ThemeSettings = { ...DEFAULT_SETTINGS, mode: "light" };
    s = withOverride(s, "light", "accent", "#aa0000");
    s = withOverride(s, "light", "surface", "#eeeeee");
    s = withOverride(s, "light", "border", "#cccccc");
    const { vars } = resolve(s, false);
    expect(vars).toMatchObject({ primary: "#aa0000", ring: "#aa0000", "accent-foreground": "#aa0000", card: "#eeeeee" });
    expect(vars.input).toBe("#cccccc");
    expect(vars.accent).toContain("#aa0000");
    expect(vars.secondary).toContain("#eeeeee");
    expect(vars.muted).toBe(vars.secondary);
    expect(vars.rule).toContain("#cccccc");
    expect(vars["primary-foreground"]).toBe(paper.light!.background);
  });

  it("keeps light and dark overrides apart", () => {
    const s = withOverride(DEFAULT_SETTINGS, "dark", "background", "#101010");
    expect(resolve(s, true).vars.background).toBe("#101010");
    expect(resolve(s, false).vars.background).toBe(paper.light!.background);
  });

  it("uses the dark overrides for OLED black", () => {
    const s = withOverride({ ...DEFAULT_SETTINGS, preset: "oled", mode: "light" }, "dark", "income", "#00ff00");
    const r = resolve(s, false);
    expect(r.scheme).toBe("dark");
    expect(r.vars.income).toBe("#00ff00");
    expect(r.vars.background).toBe("#000000");
  });
});

describe("resetting", () => {
  it("resets one colour back to the preset", () => {
    let s = withOverride(DEFAULT_SETTINGS, "light", "background", "#ffffff");
    s = withOverride(s, "light", "income", "#00ff00");
    s = withOverride(s, "light", "background", null);
    expect(s.overrides.light).toEqual({ income: "#00ff00" });
    expect(resolve({ ...s, mode: "light" }, false).vars.background).toBe(paper.light!.background);
  });

  it("resets every colour of both schemes at once", () => {
    let s: ThemeSettings = { ...DEFAULT_SETTINGS, preset: "forest", mode: "dark" };
    s = withOverride(s, "light", "background", "#ffffff");
    s = withOverride(s, "light", "accent", "#aa0000");
    s = withOverride(s, "dark", "background", "#101010");
    s = withoutOverrides(s);
    expect(s).toEqual({ ...DEFAULT_SETTINGS, preset: "forest", mode: "dark" });
    for (const dark of [false, true]) {
      expect(resolve({ ...s, mode: "system" }, dark).vars).toEqual(resolve({ ...DEFAULT_SETTINGS, preset: "forest" }, dark).vars);
    }
  });

  it("does not change the settings it was given", () => {
    const s = withOverride(DEFAULT_SETTINGS, "light", "background", "#ffffff");
    expect(DEFAULT_SETTINGS.overrides.light).toEqual({});
    withOverride(s, "light", "background", null);
    expect(s.overrides.light).toEqual({ background: "#ffffff" });
  });
});

describe("baseColors", () => {
  it("lists the preset value of each customizable colour", () => {
    const colors = baseColors("paper", "light");
    expect(Object.keys(colors)).toEqual([...COLOR_KEYS]);
    expect(colors).toMatchObject({ background: "#f7f3ec", surface: "#fffdf9", accent: "#1f3a5f", border: "#e2d9cb" });
    expect(baseColors("oled", "light").background).toBe("#000000");
  });
});

describe("parseSettings", () => {
  it("round-trips saved settings", () => {
    const s = withOverride({ ...DEFAULT_SETTINGS, mode: "dark", preset: "rose" }, "dark", "border", "#123456");
    expect(parseSettings(JSON.stringify(s))).toEqual(s);
  });

  it("falls back to the defaults for missing or broken data", () => {
    expect(parseSettings(null)).toEqual(DEFAULT_SETTINGS);
    expect(parseSettings("not json")).toEqual(DEFAULT_SETTINGS);
    expect(parseSettings("42")).toEqual(DEFAULT_SETTINGS);
  });

  it("drops unknown presets, modes, keys and values", () => {
    const raw = JSON.stringify({
      mode: "sepia",
      preset: "gold",
      overrides: { light: { background: "#ffffff", nope: "#000000", income: "red" }, dark: "x" },
    });
    expect(parseSettings(raw)).toEqual({ ...DEFAULT_SETTINGS, overrides: { light: { background: "#ffffff" }, dark: {} } });
  });
});

describe("normalizeHex", () => {
  it("accepts six or three digits, with or without #", () => {
    expect(normalizeHex("#A1B2C3")).toBe("#a1b2c3");
    expect(normalizeHex(" a1b2c3 ")).toBe("#a1b2c3");
    expect(normalizeHex("#fa0")).toBe("#ffaa00");
  });

  it("rejects anything else", () => {
    for (const bad of ["", "#12345", "#ggg000", "red", "#1234567"]) expect(normalizeHex(bad)).toBeNull();
  });
});
