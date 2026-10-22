// iOS 式的平滑圓角（squircle），做法和理由見 ADR-0005。
// CSS 的 corner-shape: squircle 在 iPhone 的 WebKit 還沒有正式支援，所以用 figma-squircle
// 依元素實際尺寸算出平滑路徑，再用 clip-path 裁切。外框、選中框會被 clip-path 裁掉，
// 所以改用 <SquircleRing> 沿同一條路徑畫線。
import { type FigmaSquircleParams, getSvgPath } from "figma-squircle";
import { type CSSProperties, type RefCallback, useCallback, useEffect, useRef, useState } from "react";
import { cn } from "cn";

/** iOS 的圓角平滑度約 0.6。 */
const SMOOTHING = 0.6;

type Corners = Pick<FigmaSquircleParams, "topLeftCornerRadius" | "topRightCornerRadius" | "bottomRightCornerRadius" | "bottomLeftCornerRadius">;
type Shape = { path: string; width: number; height: number };

export function useSquircle<T extends HTMLElement>(radius: number | Corners) {
  const [shape, setShape] = useState<Shape | null>(null);
  const observer = useRef<ResizeObserver | null>(null);
  const corners = typeof radius === "number" ? { cornerRadius: radius } : radius;
  const key = JSON.stringify(corners);

  const ref: RefCallback<T> = useCallback(
    (el) => {
      observer.current?.disconnect();
      if (!el) return;
      const measure = () => {
        const width = el.offsetWidth, height = el.offsetHeight;
        if (!width || !height) return;
        const path = getSvgPath({ ...corners, width, height, cornerSmoothing: SMOOTHING, preserveSmoothing: true });
        setShape((s) => (s?.path === path ? s : { path, width, height }));
      };
      measure();
      observer.current = new ResizeObserver(measure);
      observer.current.observe(el);
    },
    [key],
  );
  useEffect(() => () => observer.current?.disconnect(), []);

  const style: CSSProperties | undefined = shape ? { clipPath: `path("${shape.path}")` } : undefined;
  return { ref, style, shape };
}

/**
 * 沿平滑路徑畫出的框線。線的一半落在 clip-path 外會被裁掉，所以畫兩倍粗，
 * 看到的就是 width 的內框。放在 position: relative 的元素裡。
 * 加上 size-full：shadcn/ui 的按鈕會把沒寫 size-* 的 svg 縮成 16px。
 */
export function SquircleRing({ shape, width = 2, dashed, className }: { shape: Shape | null; width?: number; dashed?: boolean; className?: string }) {
  if (!shape) return null;
  return (
    <svg
      aria-hidden
      className={cn("pointer-events-none absolute inset-0 size-full", className)}
      width={shape.width}
      height={shape.height}
      viewBox={`0 0 ${shape.width} ${shape.height}`}
    >
      <path d={shape.path} fill="none" stroke="currentColor" strokeWidth={width * 2} strokeDasharray={dashed ? "6 4" : undefined} />
    </svg>
  );
}
