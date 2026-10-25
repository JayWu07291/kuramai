import { describe, expect, it } from "vitest";
import html from "../index.html?raw";
import { BOOT_KEY, DEFAULT_SETTINGS, type ThemeSettings, bootSnapshot, resolve, withOverride } from "./palette";

// index.html 裡在第一個畫面之前套用配色的 inline script。
const script = /<script>([\s\S]*?)<\/script>/.exec(html)![1];

/** 用假的 localStorage、matchMedia 和 document 跑那段 script，回傳它套上的結果。 */
function boot({ stored, systemDark, storageThrows = false }: { stored?: string; systemDark: boolean; storageThrows?: boolean }) {
  const classes = new Set<string>();
  const vars: Record<string, string> = {};
  const metas = [{ content: "" }, { content: "" }];
  const localStorage = {
    getItem: (key: string) => {
      if (storageThrows) throw new Error("SecurityError");
      return key === BOOT_KEY ? (stored ?? null) : null;
    },
  };
  const matchMedia = (query: string) => ({ matches: query === "(prefers-color-scheme: dark)" && systemDark });
  const document = {
    documentElement: {
      classList: { toggle: (name: string, on: boolean) => (on ? classes.add(name) : classes.delete(name)) },
      style: { setProperty: (name: string, value: string) => (vars[name] = value) },
    },
    querySelectorAll: (selector: string) => (selector === 'meta[name="theme-color"]' ? metas : []),
  };
  new Function("localStorage", "matchMedia", "document", script)(localStorage, matchMedia, document);
  return { dark: classes.has("dark"), vars, themeColors: metas.map((m) => m.content) };
}

const stored = (s: ThemeSettings) => JSON.stringify(bootSnapshot(s));

describe("boot script in index.html", () => {
  it("applies the saved palette before the first paint", () => {
    const s = withOverride({ ...DEFAULT_SETTINGS, preset: "rose", mode: "light" }, "light", "background", "#ffffff");
    const r = boot({ stored: stored(s), systemDark: true });
    expect(r.dark).toBe(false);
    expect(r.vars["--background"]).toBe("#ffffff");
    expect(Object.keys(r.vars)).toHaveLength(Object.keys(resolve(s, true).vars).length);
    expect(r.themeColors).toEqual(["#ffffff", "#ffffff"]);
  });

  it("follows the system when the mode says so", () => {
    const s = { ...DEFAULT_SETTINGS, preset: "ocean" };
    expect(boot({ stored: stored(s), systemDark: true })).toMatchObject({ dark: true, vars: { "--background": resolve(s, true).vars.background } });
    expect(boot({ stored: stored(s), systemDark: false })).toMatchObject({ dark: false, vars: { "--background": resolve(s, false).vars.background } });
  });

  it("keeps OLED black dark on a light system", () => {
    const r = boot({ stored: stored({ ...DEFAULT_SETTINGS, preset: "oled", mode: "light" }), systemDark: false });
    expect(r.dark).toBe(true);
    expect(r.vars["--background"]).toBe("#000000");
  });

  it("leaves the defaults in styles.css alone and follows the system when nothing is saved", () => {
    expect(boot({ systemDark: true })).toEqual({ dark: true, vars: {}, themeColors: ["", ""] });
    expect(boot({ systemDark: false }).dark).toBe(false);
  });

  it("still follows the system when localStorage is unavailable or broken", () => {
    expect(boot({ systemDark: true, storageThrows: true })).toMatchObject({ dark: true, vars: {} });
    expect(boot({ stored: "{oops", systemDark: true })).toMatchObject({ dark: true, vars: {} });
  });

  it("starts with theme-color metas matching ledger paper", () => {
    const metas = [...html.matchAll(/<meta name="theme-color" media="\(prefers-color-scheme: (\w+)\)" content="([^"]+)"/g)];
    expect(Object.fromEntries(metas.map((m) => [m[1], m[2]]))).toEqual({
      light: resolve(DEFAULT_SETTINGS, false).themeColor,
      dark: resolve(DEFAULT_SETTINGS, true).themeColor,
    });
  });
});
