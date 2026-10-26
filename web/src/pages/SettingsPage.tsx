import { RiArrowLeftSLine, RiArrowRightSLine } from "@remixicon/react";
import { type ReactNode, useState } from "react";
import type { Navigate } from "../App";
import {
  baseColors, COLOR_KEYS, COLOR_LABELS, type ColorKey, type Mode, normalizeHex, paletteOf, presetOf, PRESETS, withOverride,
  withoutOverrides,
} from "../palette";
import { setPalette, usePalette } from "../palette-store";
import { chooseTopTest, readTopTest, TOP_TESTS, type TopTest } from "../top-blur-test";
import { ChoiceToggle, PaperButton, PaperCard, PaperInput, Sheet } from "@/components/paper";
import { Button } from "@/components/ui/button";
import { ToggleGroup } from "@/components/ui/toggle-group";

const MODES: { value: Mode; label: string }[] = [
  { value: "light", label: "淺色" },
  { value: "dark", label: "深色" },
  { value: "system", label: "跟隨系統" },
];

const SCHEME_LABEL = { light: "淺色", dark: "深色" };

/** 顏色的圓形色塊。顏色是使用者挑的資料，用 inline style 套上；加一圈細線，和底色一樣時也看得到。 */
function Swatch({ color, className }: { color: string; className?: string }) {
  return <span className={`flex-none rounded-full border ${className ?? "size-6"}`} style={{ backgroundColor: color }} />;
}

function Group({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <h2 className="px-1 text-sm text-muted-foreground">{title}</h2>
      {children}
      {note && <p className="px-1 text-xs text-muted-foreground">{note}</p>}
    </section>
  );
}

/** 改一種顏色：色盤或色碼，改了立刻套用到整個 App。 */
function ColorSheet({ colorKey: key, open, onClose }: { colorKey: ColorKey; open: boolean; onClose: () => void }) {
  const { settings, scheme } = usePalette();
  const base = baseColors(settings.preset, scheme)[key];
  const override = settings.overrides[scheme][key];
  const current = override ?? base;
  // 正在打的色碼；打到合法的色碼才套用，關掉面板時丟掉。
  const [draft, setDraft] = useState<string | null>(null);
  const text = draft ?? current;
  const invalid = draft !== null && normalizeHex(draft) === null;

  // 挑回預設主題的顏色就等於重設，不留下一筆「已自訂」。
  const set = (value: string | null) => setPalette(withOverride(settings, scheme, key, value === base ? null : value));
  const close = () => {
    setDraft(null);
    onClose();
  };

  return (
    <Sheet open={open} onClose={close} title={`${COLOR_LABELS[key]}・${SCHEME_LABEL[scheme]}`}>
      {/* 原生色盤蓋在色塊上，點色塊就打開。 */}
      <label className="relative flex h-11 items-center gap-3">
        <Swatch color={current} className="size-11" />
        <span className="flex-1 text-base">從色盤挑選</span>
        <RiArrowRightSLine className="size-5 text-muted-foreground" />
        <input
          type="color"
          aria-label={`${COLOR_LABELS[key]}的色盤`}
          className="absolute inset-0 size-full cursor-pointer opacity-0"
          value={current}
          onChange={(e) => {
            setDraft(null);
            set(e.target.value);
          }}
        />
      </label>
      <div className="flex flex-col gap-1.5">
        <span className="text-sm text-muted-foreground">色碼</span>
        <PaperInput
          value={text}
          inputMode="text"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          aria-invalid={invalid}
          onChange={(e) => {
            setDraft(e.target.value);
            const hex = normalizeHex(e.target.value);
            if (hex) set(hex);
          }}
          onBlur={() => setDraft(null)}
        />
        {/* 固定一行，打錯時換成錯誤，面板高度不變。 */}
        <span className={`text-xs ${invalid ? "text-destructive" : "text-muted-foreground"}`}>
          {invalid ? "色碼是 # 加 3 或 6 位 0～9、a～f" : `預設主題的顏色是 ${base}`}
        </span>
      </div>
      <PaperButton
        disabled={!override}
        onClick={() => {
          setDraft(null);
          set(null);
        }}
      >
        重設為預設主題的顏色
      </PaperButton>
    </Sheet>
  );
}

export function SettingsPage({ navigate }: { navigate: Navigate }) {
  const { settings, scheme } = usePalette();
  // 關掉面板後保留最後一種顏色，面板滑出時標題不會跳掉。
  const [editing, setEditing] = useState<ColorKey>("background");
  const [open, setOpen] = useState(false);
  const preset = presetOf(settings.preset);
  // OLED 純黑只有深色，選了它就固定用深色，模式不能選。
  const darkOnly = !preset.light;
  const base = baseColors(settings.preset, scheme);
  const overrides = settings.overrides[scheme];
  const customized = Object.keys({ ...settings.overrides.light, ...settings.overrides.dark }).length > 0;
  const [topTest] = useState(() => readTopTest(localStorage));

  return (
    <main className="page flex flex-col gap-5 pb-[calc(24px+env(safe-area-inset-bottom))]">
      <header className="flex h-14 items-center gap-1 border-b-2 border-foreground">
        <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="返回" onClick={() => navigate.back("/")}>
          <RiArrowLeftSLine className="size-6.5" />
        </Button>
        <h1 className="flex-1 text-center text-[22px] leading-7 font-semibold">設定</h1>
        <span className="-mr-2 size-11" aria-hidden />
      </header>

      <Group title="深淺色" note={darkOnly ? "OLED 純黑只有深色" : "跟隨系統：iPhone 或電腦切換深色模式時，App 跟著換"}>
        <ToggleGroup
          spacing={1.5}
          className="w-full"
          aria-label="深淺色"
          value={[darkOnly ? "dark" : settings.mode]}
          onValueChange={(v) => v.length > 0 && setPalette({ ...settings, mode: v[0] as Mode })}
        >
          {MODES.map((m) => (
            <ChoiceToggle
              key={m.value}
              value={m.value}
              on={darkOnly ? m.value === "dark" : settings.mode === m.value}
              disabled={darkOnly}
              tall
            >
              <span className="flex-1">{m.label}</span>
            </ChoiceToggle>
          ))}
        </ToggleGroup>
      </Group>

      <Group title="預設主題">
        <ToggleGroup
          spacing={1.5}
          className="w-full flex-wrap"
          aria-label="預設主題"
          value={[preset.id]}
          onValueChange={(v) => v.length > 0 && setPalette({ ...settings, preset: v[0] })}
        >
          {PRESETS.map((p) => {
            // 色塊用這套主題目前會套用的那一組（OLED 純黑只有深色）。
            const colors = paletteOf(p, scheme);
            return (
              <ChoiceToggle key={p.id} value={p.id} on={p.id === preset.id} tall>
                <span className="flex -space-x-1.5" aria-hidden>
                  <Swatch color={colors.background} className="size-4" />
                  <Swatch color={colors.primary} className="size-4" />
                  <Swatch color={colors.expense} className="size-4" />
                </span>
                {p.name}
              </ChoiceToggle>
            );
          })}
        </ToggleGroup>
      </Group>

      <Group title={`自訂顏色・${SCHEME_LABEL[scheme]}`} note={`深色和淺色分開設定；這裡改的是${SCHEME_LABEL[scheme]}的顏色`}>
        <PaperCard>
          <ul>
            {COLOR_KEYS.map((key) => (
              <li key={key} className="border-b last:border-b-0">
                <button
                  type="button"
                  className="-mx-4 flex w-[calc(100%+2rem)] items-center gap-3 px-4 py-3 text-left active:bg-muted"
                  onClick={() => {
                    setEditing(key);
                    setOpen(true);
                  }}
                >
                  <Swatch color={overrides[key] ?? base[key]} className="size-10" />
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span>{COLOR_LABELS[key]}</span>
                    <span className="text-xs text-muted-foreground">{overrides[key] ? "已自訂" : "預設"}</span>
                  </span>
                  <span className="text-sm text-muted-foreground tabular-nums">{overrides[key] ?? base[key]}</span>
                  <RiArrowRightSLine className="size-5 text-muted-foreground" />
                </button>
              </li>
            ))}
          </ul>
        </PaperCard>
        <PaperButton className="text-destructive" disabled={!customized} onClick={() => setPalette(withoutOverrides(settings))}>
          自訂顏色全部重設（深色和淺色）
        </PaperButton>
      </Group>

      {/* 暫時的診斷（#69）：在 iPhone 上試哪種上緣的做法能讓標題列不被模糊，確認後拿掉這一組。 */}
      <Group title="上緣測試（暫時）" note="iPhone 上緣模糊的測試（#69）。選了會重新整理，看標題列還會不會被糊掉">
        <ToggleGroup
          spacing={1.5}
          className="w-full flex-col"
          aria-label="上緣測試"
          value={[topTest]}
          onValueChange={(v) => v.length > 0 && chooseTopTest(v[0] as TopTest)}
        >
          {TOP_TESTS.map((t) => (
            <ChoiceToggle key={t.value} value={t.value} on={t.value === topTest} tall>
              <span className="flex-1 text-left">{t.label}</span>
            </ChoiceToggle>
          ))}
        </ToggleGroup>
      </Group>

      <ColorSheet colorKey={editing} open={open} onClose={() => setOpen(false)} />
    </main>
  );
}
