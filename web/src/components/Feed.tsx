import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import type { FeedItem } from "../lib/demo";
import { totalMs } from "../lib/hops";
import { useReducedMotionPref } from "../lib/theme";
import { useWorkbench } from "../lib/workbench";
import { useSession } from "../lib/session";
import { Figure, Segment } from "./bits";
import { Panel, SampleNote } from "./shell/Panel";
import { Chevron, SourceGlyph } from "./shell/Icons";
import { fmtTime, SOURCE_NAME } from "./Why";

/**
 * FLIP: rows that moved slide from their old position (360 ms, the one ease), so matches visibly rise and
 * fall as a spoke is dragged. Under reduced motion rows swap in place; the crossing flash stays.
 */
function useFlip(keys: string, reduce: boolean) {
  const nodes = useRef(new Map<string, HTMLElement>());
  const prev = useRef(new Map<string, number>());
  useLayoutEffect(() => {
    const next = new Map<string, number>();
    nodes.current.forEach((el, k) => next.set(k, el.offsetTop));
    if (!reduce) {
      next.forEach((top, k) => {
        const was = prev.current.get(k);
        const el = nodes.current.get(k);
        if (was === undefined || !el || was === top) return;
        el.animate?.([{ transform: `translateY(${was - top}px)` }, { transform: "none" }], { duration: 360, easing: "cubic-bezier(.16,1,.3,1)" });
      });
    }
    prev.current = next;
  }, [keys, reduce]);
  return (k: string) => (el: HTMLElement | null) => {
    if (el) nodes.current.set(k, el);
    else nodes.current.delete(k);
  };
}

/** Score cells of items that crossed the bar get a 900 ms tint: green going up, grey going down. */
function useCrossings(items: FeedItem[]) {
  const was = useRef(new Map<string, boolean>());
  const [flash, setFlash] = useState<Record<string, "up" | "down">>({});
  const [moved, setMoved] = useState({ up: 0, down: 0 });
  useEffect(() => {
    const f: Record<string, "up" | "down"> = {};
    let up = 0, down = 0;
    for (const it of items) {
      const p = was.current.get(it.id);
      if (p !== undefined && p !== it.above) { f[it.id] = it.above ? "up" : "down"; it.above ? up++ : down++; }
      was.current.set(it.id, it.above);
    }
    if (up || down) {
      setFlash(f);
      setMoved((m) => ({ up: m.up + up, down: m.down + down }));
      const t = setTimeout(() => setFlash({}), 900);
      return () => clearTimeout(t);
    }
  }, [items]);
  return { flash, moved, resetMoved: () => setMoved({ up: 0, down: 0 }) };
}

export function FeedDock({ selectedId, onSelect, area = "a-dock", mode, onMode }: {
  selectedId: string | null; onSelect(id: string): void; area?: string; mode?: string; onMode?(m: string): void;
}) {
  const wb = useWorkbench();
  const { role } = useSession();
  const reduce = useReducedMotionPref();
  const [sort, setSort] = useState<"score" | "time">("score");
  const [openBelow, setOpenBelow] = useState(false);
  const items = useMemo(() => {
    const list = [...wb.items];
    if (sort === "time") list.sort((a, b) => Date.parse(b.event.published_at) - Date.parse(a.event.published_at));
    return list;
  }, [wb.items, sort]);
  const above = items.filter((i) => i.above);
  const below = items.filter((i) => !i.above);
  const shown = openBelow ? [...above, ...below] : above;
  const ref = useFlip(shown.map((i) => i.id).join("|"), reduce);
  const { flash, moved, resetMoved } = useCrossings(wb.items);

  // One polite announcement after a drag settles (600 ms), not one per frame.
  const [said, setSaid] = useState("");
  useEffect(() => {
    const t = setTimeout(() => {
      const parts = [`${above.length} on your wavelength`];
      if (moved.up) parts.push(`${moved.up} moved above the bar`);
      if (moved.down) parts.push(`${moved.down} moved below the bar`);
      setSaid(parts.join(", "));
      resetMoved();
    }, 600);
    return () => clearTimeout(t);
  }, [above.length, moved.up, moved.down]); // eslint-disable-line react-hooks/exhaustive-deps

  const move = (e: KeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const i = shown.findIndex((x) => x.id === selectedId);
    const next = shown[Math.max(0, Math.min(shown.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)))];
    if (!next) return;
    e.preventDefault();
    onSelect(next.id);
    document.getElementById(`row-${next.id}`)?.focus();
  };

  const sample = wb.items.some((i) => i.delivery?.sample);
  return (
    <Panel area={area} titleId="feed-title"
      title={<>Feed{(wb.mode === "demo" || role !== "owner") && <span data-mode className="pill below t-label ml-2 align-middle">{wb.mode === "demo" ? "demo" : "sandbox"}</span>}</>}
      actions={
        <>
          <p className="t-meta m-0 mr-auto hidden truncate md:block">
            <strong className="font-semibold text-match-text">{above.length} on your wavelength</strong>
            {wb.mode === "demo" && <> · {below.length} below the bar</>} · {wb.windowLabel}
            {wb.previewing && " · updating"}
          </p>
          {onMode && mode && <Segment label="Feed source" value={mode} onChange={onMode} items={[{ value: "live", label: "Live" }, { value: "replay", label: "Replay" }]} />}
          <Segment label="Sort by" value={sort} onChange={(v) => setSort(v as "score" | "time")} items={[{ value: "score", label: "Score" }, { value: "time", label: "Time" }]} />
        </>
      }
      headClass="dock-head">
      <p role="status" className="sr-only">{said}</p>
      {wb.mode === "demo" && wb.recordedAt && (
        <p className="t-meta m-0 border-b px-4 py-1" style={{ borderColor: "var(--line-soft)" }}>
          Showing real items from the {wb.windowLabel} to {fmtTime(wb.recordedAt)}, re-scored in your browser. {sample && <SampleNote>Hop timings are sample</SampleNote>}
        </p>
      )}
      <div className="scroll flex-1" tabIndex={0} aria-label="Feed table" onKeyDown={move}>
        <table className="dtable feed">
          <caption className="sr-only">Feed: items scored against your Subscription, best first</caption>
          <thead>
            <tr>
              <th scope="col" className="r w-10 hide-phone">No.</th><th scope="col" className="w-28 hide-phone">Time</th><th scope="col" className="w-10 hide-phone"><span className="sr-only">Source</span></th>
              <th scope="col">Title</th><th scope="col" className="w-[120px]">Score</th><th scope="col" className="r w-16 hide-phone">vs bar</th><th scope="col" className="r w-20 hide-phone">Hops ms</th>
            </tr>
          </thead>
          <tbody>
            {wb.itemsState === "loading" && items.length === 0 && [0, 1, 2, 3, 4].map((i) => (
              <tr key={i} aria-hidden="true"><td colSpan={7}><span className="block h-[8px] w-2/3 bg-line-soft" /></td></tr>
            ))}
            {wb.itemsState === "error" && (
              <tr><td colSpan={7} className="t-meta">Couldn't reach the live feed. Reload to retry.</td></tr>
            )}
            {wb.itemsState === "ready" && above.length === 0 && (
              <tr><td colSpan={7} className="t-meta whitespace-normal">Nothing is above the bar yet. Lower the bar or pull a spoke toward something recent.</td></tr>
            )}
            {above.map((it, i) => (
              <Row key={it.id} it={it} n={i + 1} selected={it.id === selectedId} onSelect={onSelect} flash={flash[it.id]} rowRef={ref(it.id)} />
            ))}
            {below.length > 0 && <GroupRow n={below.length} open={openBelow} onToggle={() => setOpenBelow((v) => !v)} />}
            {openBelow && below.slice(0, 60).map((it, i) => (
              <Row key={it.id} it={it} n={above.length + i + 1} selected={it.id === selectedId} onSelect={onSelect} flash={flash[it.id]} rowRef={ref(it.id)} />
            ))}
          </tbody>
        </table>
      </div>
    </Panel>
  );
}

function GroupRow({ n, open, onToggle }: { n: number; open: boolean; onToggle(): void }) {
  return (
    <tr className="group-row">
      <td colSpan={7}>
        <button type="button" aria-expanded={open} onClick={onToggle} className="t-tab flex items-center gap-2 border-0 bg-transparent p-0 text-soft">
          <Chevron size={14} className={open ? "rotate-90" : ""} /> Below the bar ({n})
        </button>
      </td>
    </tr>
  );
}

function Row({ it, n, selected, onSelect, flash, rowRef }: {
  it: FeedItem; n: number; selected: boolean; onSelect(id: string): void; flash?: "up" | "down"; rowRef: (el: HTMLElement | null) => void;
}) {
  const diff = it.score - it.threshold;
  const total = it.delivery ? totalMs(it.delivery.hops) : null;
  const pct = (v: number) => `${Math.max(0, Math.min(1, (v - 0.3) / 0.6)) * 100}%`;
  return (
    <tr ref={rowRef} data-selected={selected} className={it.above ? "" : "below-row"} onClick={() => onSelect(it.id)}>
      <td className="r t-data text-soft hide-phone">{n}</td>
      <td className="t-data text-soft hide-phone">{fmtTime(it.event.published_at)}</td>
      <td className="text-soft hide-phone" title={SOURCE_NAME[it.event.source] ?? it.event.source}><SourceGlyph source={it.event.source} /><span className="sr-only">{SOURCE_NAME[it.event.source] ?? it.event.source}</span></td>
      <td className="title-cell">
        {/* The title is the item's link (new tab); focusing or clicking it also selects the row. */}
        <a id={`row-${it.id}`} href={it.event.url} target="_blank" rel="noreferrer" aria-current={selected || undefined}
          onFocus={() => onSelect(it.id)} onClick={(e) => { e.stopPropagation(); onSelect(it.id); }}
          className={`feed-title block w-full truncate ${it.above ? "text-ink" : "text-soft"}`}>
          {it.event.title}<span className="sr-only"> (opens in a new tab)</span>
        </a>
        {/* Phones drop the time and source columns, so they ride under the title instead. */}
        <span className="phone-meta t-meta" aria-hidden="true">{SOURCE_NAME[it.event.source] ?? it.event.source} · {fmtTime(it.event.published_at)}</span>
      </td>
      <td className={flash ? `flash-${flash}` : ""}>
        <span className="flex items-center gap-2">
          <span aria-hidden="true" className="relative h-[6px] w-16 flex-none bg-tint" style={{ border: "1px solid var(--line-soft)" }}>
            <span className="absolute inset-y-0 left-0" style={{ width: pct(it.score), background: it.above ? "var(--match)" : "var(--ink-faint)" }} />
            <span className="absolute inset-y-[-4px] w-[2px] bg-ink-strong" style={{ left: pct(it.threshold) }} />
          </span>
          <span className={`t-data ${it.above ? "text-match-text" : "text-soft"}`}>{it.above ? <Figure value={it.score} /> : it.score.toFixed(2)}</span>
        </span>
      </td>
      <td className={`r t-data hide-phone ${diff >= 0 ? "text-match-text" : "text-soft"}`}>{diff >= 0 ? "+" : "−"}{Math.abs(diff).toFixed(2)}</td>
      <td className="r t-data text-soft hide-phone">{total ?? "–"}</td>
    </tr>
  );
}
