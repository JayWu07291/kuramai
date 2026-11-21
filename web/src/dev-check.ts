export const FONT_SIZES = [12, 14, 16, 22, 28];
export const FONT_WEIGHTS = [400, 600];
export const MIN_CONTRAST = 4.5;
export const TAP_MIN = 44;
export const TAP_EXCEPTIONS = [32, 40];

export type Rgba = [number, number, number, number];

export function parseColor(value: string): Rgba | null {
  const rgb = value.match(/^rgba?\(([^)]+)\)$/);
  if (rgb) {
    const [r, g, b, a = "1"] = rgb[1].split(/[\s,/]+/).filter(Boolean);
    return [Number(r), Number(g), Number(b), alpha(a)];
  }
  const srgb = value.match(/^color\(srgb ([^)]+)\)$/);
  if (srgb) {
    const [r, g, b, a = "1"] = srgb[1].split(/[\s/]+/).filter(Boolean);
    return [Number(r) * 255, Number(g) * 255, Number(b) * 255, alpha(a)];
  }
  return null;
}

const alpha = (a: string) => (a.endsWith("%") ? Number(a.slice(0, -1)) / 100 : Number(a));

export function composite(top: Rgba, bottom: Rgba): Rgba {
  const a = top[3];
  return [0, 1, 2].map((i) => top[i] * a + bottom[i] * (1 - a)).concat(1) as Rgba;
}

function luminance([r, g, b]: Rgba) {
  const [lr, lg, lb] = [r, g, b].map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * lr + 0.7152 * lg + 0.0722 * lb;
}

export function contrastRatio(a: Rgba, b: Rgba) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

export type TextSample = { text: string; fontSize: number; fontWeight: number; color: Rgba; background: Rgba };
export type TapSample = { text: string; height: number };

const round = (n: number) => Math.round(n * 100) / 100;

export function evaluate(texts: TextSample[], taps: TapSample[]) {
  return {
    fontSizes: texts.filter((t) => !FONT_SIZES.includes(t.fontSize)).map((t) => `${t.fontSize}px ${t.text}`),
    fontWeights: texts.filter((t) => !FONT_WEIGHTS.includes(t.fontWeight)).map((t) => `${t.fontWeight} ${t.text}`),
    contrast: texts
      .map((t) => ({ t, ratio: contrastRatio(composite(t.color, t.background), t.background) }))
      .filter(({ ratio }) => ratio < MIN_CONTRAST)
      .map(({ t, ratio }) => `${round(ratio)}:1 ${t.text}`),
    tapTargets: taps
      .filter((t) => t.height < TAP_MIN && !TAP_EXCEPTIONS.includes(Math.round(t.height)))
      .map((t) => `${round(t.height)}px ${t.text}`),
  };
}

const WHITE: Rgba = [255, 255, 255, 1];
const label = (el: Element) => (el.textContent ?? "").trim().slice(0, 24) || el.getAttribute("aria-label") || el.tagName;

function visible(el: Element) {
  const r = el.getBoundingClientRect();
  if (r.width === 0 || r.height === 0 || r.bottom < 0 || r.top > innerHeight) return false;
  for (let e: Element | null = el; e; e = e.parentElement) {
    const s = getComputedStyle(e);
    if (s.visibility === "hidden" || s.display === "none" || Number(s.opacity) < 1) return false;
    if (e.matches("[disabled], [aria-disabled=true], [data-disabled]")) return false;
  }
  return true;
}

function backgroundOf(el: Element): Rgba {
  const layers: Rgba[] = [];
  for (let e: Element | null = el; e; e = e.parentElement) {
    const c = parseColor(getComputedStyle(e).backgroundColor);
    if (c && c[3] > 0) {
      layers.push(c);
      if (c[3] === 1) break;
    }
  }
  return layers.reduceRight<Rgba>((under, top) => composite(top, under), WHITE);
}

function sampleTexts(root: Element): TextSample[] {
  return [...root.querySelectorAll("*")]
    .filter((el) => [...el.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim()))
    .filter(visible)
    .map((el) => {
      const s = getComputedStyle(el);
      return {
        text: label(el),
        fontSize: parseFloat(s.fontSize),
        fontWeight: Number(s.fontWeight),
        color: parseColor(s.color) ?? [0, 0, 0, 1],
        background: backgroundOf(el),
      };
    });
}

function sampleTaps(root: Element): TapSample[] {
  return [...root.querySelectorAll("button, a[href], [role=button], [role=tab]")]
    .filter(visible)
    .map((el) => ({ text: label(el), height: el.getBoundingClientRect().height }));
}

const panelHeight = () => {
  const panel = document.querySelector("main > section");
  return panel ? round(panel.getBoundingClientRect().height) : null;
};

const gridCellHeights = () => [
  ...new Set([...document.querySelectorAll("main [role=group] > *")].map((e) => round(e.getBoundingClientRect().height))),
];

export function check(root: Element = document.body) {
  return { viewport: `${innerWidth}×${innerHeight}`, panel: panelHeight(), gridCells: gridCellHeights(), ...evaluate(sampleTexts(root), sampleTaps(root)) };
}

export function click(text: string) {
  const el = [...document.querySelectorAll<HTMLElement>("button, [role=button], [role=tab], a")].find(
    (b) => (b.textContent ?? "").trim() === text || b.getAttribute("aria-label") === text,
  );
  if (!el) throw new Error(`找不到「${text}」`);
  el.click();
}

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

export async function steps(texts: string[], waitMs = 800) {
  const after: { step: string; panel: number | null }[] = [{ step: "開始", panel: panelHeight() }];
  for (const text of texts) {
    click(text);
    await wait(waitMs);
    after.push({ step: text, panel: panelHeight() });
  }
  return { heights: [...new Set(after.map((a) => a.panel))], after };
}

export function install() {
  Object.assign(window, { __ledgerCheck: Object.assign(check, { click, steps }) });
}
