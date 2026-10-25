// 這台裝置的配色設定：存在 localStorage（不進 D1、不同步），套用到 <html> 的主題變數。
// 怎麼算出顏色在 palette.ts；第一個畫面之前的套用在 index.html。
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
/** usePalette 回傳的值；換了才換新的物件，React 才知道要重繪。 */
let state = { settings, ...resolve(settings, media.matches) };

function apply() {
  const resolved = resolve(settings, media.matches);
  state = { settings, ...resolved };
  const root = document.documentElement;
  // 換配色時暫時關掉 transition：不然帶 transition 的元素會從舊配色淡成新配色，看起來像閃一下。
  root.classList.add("palette-switching");
  root.classList.toggle("dark", resolved.scheme === "dark");
  for (const [name, value] of Object.entries(resolved.vars)) root.style.setProperty(`--${name}`, value);
  for (const meta of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) meta.content = resolved.themeColor;
  // 先讓瀏覽器用新顏色算一次樣式，再把 transition 開回來。
  getComputedStyle(root).color;
  setTimeout(() => root.classList.remove("palette-switching"), 1);
  for (const listener of listeners) listener();
}

/** 換設定：立刻套用並存起來，不用按儲存。存不了（無痕模式）時照樣套用，只是下次打開回到預設配色。 */
export function setPalette(next: ThemeSettings) {
  settings = next;
  apply();
  try {
    localStorage.setItem(SETTINGS_KEY, JSON.stringify(settings));
    localStorage.setItem(BOOT_KEY, JSON.stringify(bootSnapshot(settings)));
  } catch {
    // 存不了只影響下次打開。
  }
}

/** App 載入時呼叫：套用設定，並在選「跟隨系統」時跟著系統切換深淺色。 */
export function startPalette() {
  media.addEventListener("change", apply);
  // 也重存一次快照：更新 App 後預設主題可能變了，下次打開才不會先套上舊的。
  setPalette(settings);
}

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => listeners.delete(listener);
};

/** 目前的設定和實際套用的結果（scheme 是深色還是淺色）。 */
export function usePalette() {
  return useSyncExternalStore(subscribe, () => state);
}
