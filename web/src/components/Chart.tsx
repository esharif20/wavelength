import { useEffect, useRef } from "react";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";
import { tokenValue, useTheme } from "../lib/theme";

export interface Series {
  label: string;
  /** CSS colour or var(...), resolved at draw time; a theme change redraws. */
  color: string;
  values: (number | null)[];
}

const css = (v: string) => (v.startsWith("var(") ? tokenValue(v.slice(4, -1), "#888") : v);

/**
 * One uPlot chart drawn to the blueprint: Asap axes, four quiet grid lines, no legend box. Series are
 * labelled directly at their last point, and the selected run is a vertical rule with its values.
 */
export function Chart({ title, x, series, unit, selected, onSelect, xLabels, empty = "No finished runs yet." }: {
  empty?: string; title: string; x: number[]; series: Series[]; unit?: string; selected?: number; onSelect?(i: number): void; xLabels?: string[];
}) {
  const host = useRef<HTMLDivElement>(null);
  const theme = useTheme();
  useEffect(() => {
    const el = host.current;
    if (!el || x.length === 0) return;
    const soft = css("var(--ink-soft)"), rule = css("var(--line-soft)"), line = css("var(--line)"), ink = css("var(--ink-strong)");
    const font = `13px ${getComputedStyle(document.documentElement).getPropertyValue("--font-text") || "sans-serif"}`;
    const dataFont = `500 12px ${getComputedStyle(document.documentElement).getPropertyValue("--font-data") || "monospace"}`;
    const size = () => ({ width: el.clientWidth || 320, height: Math.max(160, el.clientHeight || 240) });
    const plot = new uPlot(
      {
        ...size(),
        padding: [16, 96, 0, 0],
        legend: { show: false },
        cursor: { drag: { x: false, y: false }, points: { show: false } },
        scales: { x: { time: false, range: (_u, a, b) => [a - 0.4, b + 0.4] } },
        axes: [
          { stroke: soft, font, grid: { show: false }, ticks: { show: false }, incrs: [1], values: (_u, v) => v.map((n) => (Number.isInteger(n) ? xLabels?.[n - 1] ?? `#${n}` : "")) },
          { stroke: soft, font, size: 56, grid: { stroke: rule, width: 1 }, ticks: { show: false }, splits: (u) => { const [a, b] = [u.scales.y.min ?? 0, u.scales.y.max ?? 1]; return [0, 1, 2, 3].map((i) => a + ((b - a) * i) / 3); }, values: (_u, v) => v.map((n) => `${+n.toFixed(n < 2 ? 2 : 0)}${unit ? " " + unit : ""}`) },
        ],
        series: [{ label: "Run" }, ...series.map((s) => ({ label: s.label, stroke: css(s.color), width: 2, points: { size: 6, fill: css("var(--panel)"), stroke: css(s.color), width: 2 } }))],
        hooks: {
          draw: [(u) => {
            const c = u.ctx;
            const dpr = devicePixelRatio || 1;
            c.save();
            // Selected run: a vertical rule.
            if (selected !== undefined) {
              const px = u.valToPos(x[selected], "x", true);
              c.strokeStyle = line; c.lineWidth = 1 * dpr;
              c.beginPath(); c.moveTo(px, u.bbox.top); c.lineTo(px, u.bbox.top + u.bbox.height); c.stroke();
            }
            // Direct labels at each series' last point.
            c.font = dataFont.replace("12px", `${12 * dpr}px`);
            c.textBaseline = "middle";
            series.forEach((s, i) => {
              const vals = s.values;
              let j = vals.length - 1;
              while (j >= 0 && vals[j] == null) j--;
              if (j < 0) return;
              c.fillStyle = i === series.length - 1 ? ink : css(s.color);
              // In the right gutter, level with the last point, so the label never sits on a line.
              c.fillText(s.label, u.bbox.left + u.bbox.width + 12 * dpr, u.valToPos(vals[j] as number, "y", true));
            });
            c.restore();
          }],
        },
      },
      [x, ...series.map((s) => s.values)] as uPlot.AlignedData,
      el,
    );
    const click = () => {
      const i = plot.cursor.idx;
      if (i != null && onSelect) onSelect(i);
    };
    plot.over.addEventListener("click", click);
    const ro = new ResizeObserver(() => plot.setSize(size()));
    ro.observe(el);
    return () => { ro.disconnect(); plot.over.removeEventListener("click", click); plot.destroy(); };
  }, [x, series, unit, theme, onSelect, xLabels, selected]);

  return (
    <figure className="m-0 flex h-full min-h-0 flex-col">
      <figcaption className="sr-only">{title}</figcaption>
      {x.length === 0 ? <p className="t-meta m-0">{empty}</p> : <div ref={host} className="min-h-0 flex-1" />}
    </figure>
  );
}
