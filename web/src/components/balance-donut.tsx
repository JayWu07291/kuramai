import { ArcElement, Chart, DoughnutController } from "chart.js";
import { useEffect, useRef } from "react";
import { usePalette } from "@/palette-store";

Chart.register(DoughnutController, ArcElement);

export function BalanceDonut({ expense, income }: { expense: number; income: number }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const { vars } = usePalette();

  useEffect(() => {
    const el = canvas.current;
    if (!el) return;
    const css = getComputedStyle(el);
    const color = (name: string) => css.getPropertyValue(name).trim();
    const values = [Math.max(expense, 0), Math.max(income, 0)];
    const empty = values.every((v) => v === 0);

    const chart = new Chart(el, {
      type: "doughnut",
      data: {
        datasets: [{
          data: empty ? [1] : values,
          backgroundColor: empty ? [color("--border")] : [color("--expense"), color("--income")],
          borderWidth: 0,
        }],
      },
      options: { cutout: "92%", animation: false, events: [], maintainAspectRatio: false },
    });
    return () => chart.destroy();
  }, [expense, income, vars]);

  return <canvas ref={canvas} aria-hidden />;
}
