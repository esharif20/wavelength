import { useEffect, useRef } from "react";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";

export interface Series {
  label: string;
  /** CSS colour or var(...). Resolved at draw time so theme changes need a re-mount, which is fine for a lab chart. */
  color: string;
  values: (number | null)[];
}

const css = (v: string) => (v.startsWith("var(") ? getComputedStyle(document.documentElement).getPropertyValue(v.slice(4, -1)).trim() || "#888" : v);

export function Chart({ title, x, series, unit, height = 150 }: { title: string; x: number[]; series: Series[]; unit?: string; height?: number }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = host.current;
    if (!el || x.length === 0) return;
    const ink = css("var(--ink-soft)");
    const plot = new uPlot(
      {
        width: el.clientWidth || 320,
        height,
        padding: [8, 8, 0, 0],
        legend: { show: true, live: false },
        cursor: { drag: { x: false, y: false } },
        scales: { x: { time: false } },
        axes: [
          { stroke: ink, grid: { show: false }, ticks: { show: false }, incrs: [1, 2, 5, 10, 20, 50], font: "12px var(--font-mono)", values: (_u, v) => v.map((n) => `#${n}`) },
          { stroke: ink, grid: { stroke: css("var(--miss)") + "33" }, font: "12px var(--font-mono)", size: 48 },
        ],
        series: [{ label: "Run" }, ...series.map((s) => ({ label: s.label + (unit ? ` (${unit})` : ""), stroke: css(s.color), width: 2, points: { size: 5 } }))],
      },
      [x, ...series.map((s) => s.values)] as uPlot.AlignedData,
      el,
    );
    const ro = new ResizeObserver(() => plot.setSize({ width: el.clientWidth, height }));
    ro.observe(el);
    return () => { ro.disconnect(); plot.destroy(); };
  }, [x, series, unit, height]);

  return (
    <figure className="m-0">
      <figcaption className="mb-1 text-sm font-semibold">{title}</figcaption>
      {x.length === 0 ? <p className="m-0 text-sm text-soft">No finished runs yet.</p> : <div ref={host} />}
    </figure>
  );
}
