// 首頁的結餘甜甜圈圖：月支出和月收入的比例。圖用 Chart.js 畫在 canvas 上，
// canvas 吃不到 Tailwind class，所以顏色在畫圖時從主題變數讀出來，不寫死色碼（web/README.md）。
import { ArcElement, Chart, DoughnutController } from "chart.js";
import { useEffect, useRef } from "react";
import { usePalette } from "@/palette-store";

// 只註冊甜甜圈圖用得到的部分，避免把整個 Chart.js 打包進來。
Chart.register(DoughnutController, ArcElement);

/** 放在有固定尺寸的容器裡；兩者都是 0 時畫一圈 border 色（細線）的空環。 */
export function BalanceDonut({ expense, income }: { expense: number; income: number }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  // 換配色時重畫，顏色才會跟著換。
  const { vars } = usePalette();

  useEffect(() => {
    const el = canvas.current;
    if (!el) return;
    const css = getComputedStyle(el);
    const color = (name: string) => css.getPropertyValue(name).trim();
    // 盤點多出來的現金會讓月支出變成負的，畫圖時當成 0。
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
      // 細環：朱紅只當比例的線條，不讓一整片色塊搶過中間的結餘（設計系統：朱紅只用在支出金額和錯誤）。
      options: { cutout: "92%", animation: false, events: [], maintainAspectRatio: false },
    });
    return () => chart.destroy();
  }, [expense, income, vars]);

  return <canvas ref={canvas} aria-hidden />;
}
