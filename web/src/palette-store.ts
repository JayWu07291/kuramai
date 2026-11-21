import { useSyncExternalStore } from "react";
import { BOOT_KEY, bootSnapshot, parseSettings, resolve, type ThemeSettings } from "./palette";

const SETTINGS_KEY = "ledger.palette";

const media = matchMedia("(prefers-color-scheme: dark)");
const listeners = new Set<() => void>();

function load() {
  try {
    return parseSettings(localStorage.getItem(SETTINGS_KEY));
  } catch {
    return parseSettings(null);
  }
}

let settings = load();
let state = { settings, ...resolve(settings, media.matches) };

function apply() {
  const resolved = resolve(settings, media.matches);
  state = { settings, ...resolved };
  const root = document.documentElement;
  root.classList.add("palette-switching");
  root.classList.toggle("dark", resolved.scheme === "dark");
  for (const [name, value] of Object.entries(resolved.vars)) root.style.setProperty(`--${name}`, value);
  for (const meta of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) meta.content = resolved.themeColor;
  getComputedStyle(root).color;
  setTimeout(() => root.classList.remove("palette-switching"), 1);
  for (const listener of listeners) listener();
}

export function setPalette(next: ThemeSettings) {
  settings = next;
  apply();
  try {
    localStorage.setItem(SETTINGS_KEY, JSON.stringify(settings));
    localStorage.setItem(BOOT_KEY, JSON.stringify(bootSnapshot(settings)));
  } catch {}
}

export function startPalette() {
  media.addEventListener("change", apply);
  setPalette(settings);
}

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => listeners.delete(listener);
};

export function usePalette() {
  return useSyncExternalStore(subscribe, () => state);
}
