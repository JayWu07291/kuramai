import { type FigmaSquircleParams, getSvgPath } from "figma-squircle";
import { type CSSProperties, type RefCallback, useCallback, useEffect, useRef, useState } from "react";
import { cn } from "cn";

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
