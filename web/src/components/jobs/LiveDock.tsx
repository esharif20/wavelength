import { memo, useEffect, useMemo, useRef, useState } from "react";
import { held } from "../../lib/held";
import { blipsOf, legsOf, reasonOf, SHOW_ANYWAY, BAR_RING, FAMILIES, legMs, msText, NODES, stopOf, type Blip } from "../../lib/liveradar";
import type { Activity, InboxItem } from "../../lib/jobtypes";
import { useReducedMotionPref } from "../../lib/theme";
import { sounds } from "../../lib/sound/sounds";
import { num } from "../../lib/jobs";
import { useJobs } from "./JobRadar";

export type LiveMode = "radar" | "pipeline";

/** One full turn of the sweep. */
const TURN_MS = 4000;
/** How long a new arrival glows. */
const GLOW_MS = 2400;
const TAU = Math.PI * 2;

const startOfDay = () => { const d = new Date(); d.setHours(0, 0, 0, 0); return d.getTime(); };

/** live: a new arrival, not yet in the figures until it reaches each node (replays and bursts only move). */
interface Dot { b: Blip; t0: number; legs: number[]; stop: number; reached: number; live?: boolean }
interface Colors { active: string; match: string; ink: string; soft: string; faint: string; line: string; lineSoft: string; panel: string; text: string; data: string }

/**
 * The Live dock (owner ask): today's jobs as a radar, or as dots down the pipeline. Numbers and motion, no
 * sentences. Everything moving is drawn on one canvas from one requestAnimationFrame loop; React renders only when the
 * data changes, and hover writes the tooltip's text and transform directly.
 */
// Memoised: the dock's own pop-up and fold state re-render TripDock without changing what the canvas shows.
export const LiveDock = memo(function LiveDock({ mode, items, activity, arrival, picked = "", steered = 0 }: { mode: LiveMode; items: InboxItem[]; activity: Activity | null;
  /** Changes each time a dial is released: the picks run router, matcher, You once (final-4 N6). */
  steered?: number;
  /** Today's picks as the list shows them (ids joined by ","): each one reaches You, fill or routed. */
  picked?: string;
  /** The newest live arrival and a counter that changes each time one lands (or is simulated). */
  arrival: { it: InboxItem; n: number } | null }) {
  const day = startOfDay();
  const blips = useMemo(() => blipsOf(items, activity?.events ?? [], day, new Set(picked.split(","))), [items, activity, day, picked]);
  const wrap = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const tip = useRef<HTMLDivElement>(null);
  const reduce = useReducedMotionPref();
  const { api } = useJobs();
  // A removed blip, clicked: its reason and "Show anyway", pinned beside it until dismissed.
  const [card, setCard] = useState<{ b: Blip; x: number; y: number } | null>(null);
  const [shown, setShown] = useState<Record<string, "saving" | "done" | "failed">>({});
  const showAnyway = (b: Blip) => {
    if (!api || !b.ev) return;
    const ev = b.ev;
    setShown((s) => ({ ...s, [b.id]: "saving" }));
    // The label teaches the rules; the inbox listens for SHOW_ANYWAY and lists the job at once.
    api.label(b.id, "show_anyway").then(() => { setShown((s) => ({ ...s, [b.id]: "done" })); window.dispatchEvent(new CustomEvent(SHOW_ANYWAY, { detail: ev })); },
      () => setShown((s) => ({ ...s, [b.id]: "failed" })));
  };
  const openCard = useRef(setCard);
  openCard.current = setCard;
  // The loop reads these refs; React only writes them.
  const data = useRef({ blips, mode, glows: new Map<string, number>(), dots: [] as Dot[], settled: settle(blips), lastMs: [null, null, null, null] as (number | null)[], hover: null as Blip | null, dirty: true });
  // Arrivals that landed since the inbox was read: kept apart so a re-render (which hands in the inbox's blips again)
  // doesn't wipe them; once the inbox holds one it is dropped from here. Capped: the radar is today's, not a log.
  const extra = useRef<Blip[]>([]);
  const ids = useMemo(() => new Set(blips.map((b) => b.id)), [blips]);
  extra.current = extra.current.filter((b) => !ids.has(b.id)).slice(-200);
  data.current.blips = extra.current.length ? [...blips, ...extra.current] : blips;
  data.current.settled = settle(data.current.blips);
  data.current.dirty = true;

  // Switching to the pipeline replays today's arrivals as dots over figures that already show today's totals (they
  // used to count up from 0, so You read 0 beside "6/8 picked today" for seconds: final-4 N6).
  useEffect(() => {
    const d = data.current;
    d.mode = mode;
    d.dirty = true;
    if (mode !== "pipeline") return;
    // Each hop starts at its newest known time, not "–" (final-3 F2): the replay then updates it as dots pass.
    // A hop no job of today has timed (You: today's picks may all be fills) falls back to the inbox's newest routed
    // delivery of any day.
    const older = items.filter((x) => x.hops?.matched && x.hops.delivered).sort((a, b) => Date.parse(a.hops!.delivered!) - Date.parse(b.hops!.delivered!)).map((x) => legsOf(x.hops));
    const newest = (i: number, xs: (number | null)[][]) => { for (let j = xs.length - 1; j >= 0; j--) { const v = xs[j][i]; if (v !== null) return v; } return null; };
    d.lastMs = [0, 1, 2, 3].map((i) => newest(i, d.blips.map((b) => b.legs)) ?? newest(i, older));
    const now = performance.now(), list = d.blips.slice(-120), gap = Math.min(140, 3200 / Math.max(1, list.length));
    d.dots = list.map((b, i) => dotOf(b, now + i * gap));
  }, [mode, blips.length > 0]); // eslint-disable-line react-hooks/exhaustive-deps

  // A live arrival: it pings on the radar with a glow and Spaceship's arrival note, and runs down the pipeline.
  const seen = useRef(arrival?.n ?? 0);
  useEffect(() => {
    if (!arrival || arrival.n === seen.current) return;
    seen.current = arrival.n;
    const d = data.current;
    const b = blipsOf([{ ...arrival.it, hops: { ...arrival.it.hops, delivered: arrival.it.hops?.delivered || new Date().toISOString() } }], [], 0)[0];
    if (!b) return;
    if (!d.blips.some((x) => x.id === b.id)) { extra.current.push(b); d.blips = [...d.blips, b]; d.settled = settle(d.blips); }
    d.glows.set(b.id, performance.now());
    d.dots.push({ ...dotOf(b, performance.now()), live: true });
    d.dirty = true;
    const r = canvas.current?.getBoundingClientRect();
    sounds.jobArrived(b.score, r ? r.left + r.width / 2 + scrollX : innerWidth / 2);
  }, [arrival]);

  // A dial released: today's picks leave the router together, so routing by meaning visibly answers the steer.
  const steeredSeen = useRef(steered);
  useEffect(() => {
    if (steered === steeredSeen.current) return;
    steeredSeen.current = steered;
    const d = data.current;
    if (d.mode !== "pipeline") return;
    const now = performance.now();
    const picks = d.blips.filter((b) => b.fate === "picked").slice(-12);
    picks.forEach((b, i) => {
      const dot = dotOf(b, 0);
      // Start at the router: shift t0 back by the first two (squeezed) legs, and stagger the burst a little.
      d.dots.push({ ...dot, t0: now + i * 70 - (dot.legs[0] ?? 0) - (dot.legs[1] ?? 0), reached: 2 });
    });
    d.dirty = true;
  }, [steered]);

  useEffect(() => {
    const cv = canvas.current, box = wrap.current;
    // jsdom (tests) has no canvas: the dock is then its figures and its list of links.
    if (!cv || !box || /jsdom/i.test(navigator.userAgent)) return;
    const ctx = cv.getContext("2d");
    if (!ctx) return;
    let w = 0, h = 0, dpr = 1, raf = 0, colors = readColors(), still: HTMLCanvasElement | null = null, sweep: HTMLCanvasElement | null = null, pipe: HTMLCanvasElement | null = null;
    // Both modes' static layers are painted when the size or theme changes, not on the first frame after a switch:
    // painting the pipeline's on the switch (and shaping its fonts for the first time) made that frame 33 ms at 6x.
    const paintStills = () => { if (!w || !h) return; still = radarStill(radarGeo(w, h), colors, dpr); sweep = sweepWedge(radarGeo(w, h).R, colors, dpr); pipe = pipeStill(w, h, colors, dpr); };
    const geo = () => radarGeo(w, h);
    const resize = () => {
      const r = box.getBoundingClientRect();
      dpr = Math.min(2, devicePixelRatio || 1);
      w = Math.round(r.width); h = Math.round(r.height);
      cv.width = Math.max(1, w * dpr); cv.height = Math.max(1, h * dpr);
      cv.style.width = `${w}px`; cv.style.height = `${h}px`;
      paintStills();
      data.current.dirty = true;
      if (reduce) draw(performance.now());
    };
    const ro = new ResizeObserver(resize);
    ro.observe(box);
    const redraw = () => draw(performance.now());
    box.addEventListener("wl:redraw", redraw);
    // A theme switch changes the custom properties the canvas was painted with.
    const mo = new MutationObserver(() => { colors = readColors(); paintStills(); data.current.dirty = true; if (reduce) draw(performance.now()); });
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-theme", "style"] });
    const t0 = performance.now();

    function draw(t: number) {
      const d = data.current;
      ctx!.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx!.clearRect(0, 0, w, h);
      if (!w || !h) return;
      if (d.mode === "radar") {
        const g = geo();
        if (!still) still = radarStill(g, colors, dpr);
        if (!sweep) sweep = sweepWedge(g.R, colors, dpr);
        // At its own size: the still is only as wide as the radar and its labels, so stretching it to the canvas
        // pulled the family names sideways off their sectors.
        ctx!.drawImage(still, 0, 0, still.width / dpr, still.height / dpr);
        const a = reduce ? 0 : (((t - t0) / TURN_MS) * TAU) % TAU;
        if (!reduce) {
          ctx!.save();
          ctx!.translate(g.cx, g.cy);
          ctx!.rotate(a - Math.PI / 2);
          ctx!.drawImage(sweep, -g.R, -g.R, g.R * 2, g.R * 2);
          ctx!.restore();
        }
        drawBlips(ctx!, g, d.blips, a, t - t0, t, d.glows, d.hover, colors, reduce);
      } else {
        if (!pipe) pipe = pipeStill(w, h, colors, dpr);
        ctx!.drawImage(pipe, 0, 0, w, h);
        drawPipeline(ctx!, w, h, d, t, colors);
      }
      d.dirty = false;
    }
    // The pipeline is still between arrivals: redraw it only when something changed or a dot is moving. The dock is
    // always open now (identity layout), and a full-canvas redraw every frame cost Stretch drags a frame at 6x.
    // Not while a dial is held (lib/held.ts): the drag's frames are the list's and the radar's (6x trace, 2026-12-04).
    const loop = (t: number) => { const d = data.current; if (!held.now && (d.mode === "radar" || d.dirty || d.dots.length)) draw(t); raf = requestAnimationFrame(loop); };
    resize();
    if (!reduce) raf = requestAnimationFrame(loop);

    // Hover and click find the nearest blip in the radar; the tooltip is written here, not through React.
    const pick = (e: PointerEvent | MouseEvent): Blip | null => {
      if (data.current.mode !== "radar") return null;
      const r = cv.getBoundingClientRect(), x = e.clientX - r.left, y = e.clientY - r.top, g = geo();
      let best: Blip | null = null, bd = 12 * 12;
      for (const b of data.current.blips) {
        const [bx, by] = blipXY(g, b), dd = (bx - x) ** 2 + (by - y) ** 2;
        if (dd < bd) { bd = dd; best = b; }
      }
      return best;
    };
    const move = (e: PointerEvent) => {
      const b = pick(e), el = tip.current;
      data.current.hover = b;
      cv.style.cursor = b ? "pointer" : "";
      if (!el) return;
      if (!b) { el.hidden = true; return; }
      const [bx, by] = blipXY(geo(), b);
      el.hidden = false;
      el.firstElementChild!.textContent = b.title;
      el.lastElementChild!.textContent = b.company;
      el.style.transform = `translate(${Math.round(bx + 12)}px, ${Math.round(by - 8)}px)`;
      if (reduce) draw(performance.now());
    };
    const leave = () => { data.current.hover = null; if (tip.current) tip.current.hidden = true; };
    const click = (e: MouseEvent) => {
      const b = pick(e);
      if (!b) { openCard.current(null); return; }
      if (b.fate === "removed" && b.ev) { const [bx, by] = blipXY(geo(), b); openCard.current({ b, x: bx, y: by }); return; }
      openCard.current(null);
      if (b.listed) location.hash = `#/jobs/${b.id}`;
      else window.open(b.url, "_blank", "noopener,noreferrer");
    };
    cv.addEventListener("pointermove", move);
    cv.addEventListener("pointerleave", leave);
    cv.addEventListener("click", click);
    return () => {
      cancelAnimationFrame(raf); ro.disconnect(); mo.disconnect(); box.removeEventListener("wl:redraw", redraw);
      cv.removeEventListener("pointermove", move); cv.removeEventListener("pointerleave", leave); cv.removeEventListener("click", click);
    };
  }, [reduce]);

  useEffect(() => {
    if (!card) return;
    const esc = (e: KeyboardEvent) => { if (e.key === "Escape") setCard(null); };
    document.addEventListener("keydown", esc);
    return () => document.removeEventListener("keydown", esc);
  }, [card]);
  useEffect(() => { if (mode !== "radar") setCard(null); }, [mode]);

  // Reduced motion draws only when something changed (no loop): a resize, a mode switch or new data.
  useEffect(() => { if (reduce) wrap.current?.dispatchEvent(new Event("wl:redraw")); }, [reduce, blips, mode]);

  // The three figures count one set, today's arrivals (live ones too), so Today equals Ingest and is never less than
  // Good fits plus Removed (final-6 F1: earlier days' picks counted in Good fits read 10 / 6 / 6). Those picks still
  // reach the matcher and You on the canvas.
  const all = data.current.blips.filter((b) => b.today);
  const arrived = all.length;
  const above = all.filter((b) => b.fate === "picked" || b.fate === "above").length;
  const removed = all.filter((b) => b.fate === "removed").length;
  const label = mode === "radar"
    ? `Radar: ${arrived} jobs today, ${above} good fits, ${removed} removed`
    : `Pipeline: ${arrived} jobs today through ingest, embedder, router, matcher, you`;
  return (
    <div className="live">
      <div ref={wrap} className="live-stage">
        <canvas ref={canvas} role="img" aria-label={label} />
        <div ref={tip} className="live-tip" hidden><b className="t-tab block" /><span className="t-meta block" /></div>
        {card && <RemovedCard b={card.b} x={card.x} y={card.y} state={shown[card.b.id]} onShow={() => showAnyway(card.b)} onClose={() => setCard(null)} />}
      </div>
      {/* In both modes: dropping the column on a switch resized the canvas mid-replay (a 33 ms frame at 6x). */}
      {(
        <dl className="live-stats m-0" aria-label="Today">
          <div><dt className="t-eyebrow">Today</dt><dd className="t-num">{num(arrived)}</dd></div>
          <div><dt className="t-eyebrow">Good fits</dt><dd className="t-num is-hue">{num(above)}</dd></div>
          <div><dt className="t-eyebrow">Removed</dt><dd className="t-num">{num(removed)}</dd></div>
        </dl>
      )}
      {/* The canvas can't take focus: the same jobs as links, shown when a keyboard user tabs into them. */}
      <ul className="live-list sr-only focus-within:not-sr-only" aria-label="Today's jobs">
        {blips.slice(-40).map((b) => (
          <li key={b.id}>
            {b.listed ? <a href={`#/jobs/${b.id}`}>{b.title}, {b.company}</a> : <a href={b.url} target="_blank" rel="noreferrer">{b.title}, {b.company}</a>}
            {/* Shown anyway, the job joins today's picks (a picked blip now), and still says so here. */}
            {shown[b.id] === "done" ? <> · <ShowAnyway state="done" title={b.title} onShow={() => {}} /></>
              : b.fate === "removed" && b.ev && <> · {reasonOf(b.ev.rule)} <ShowAnyway state={shown[b.id]} title={b.title} onShow={() => showAnyway(b)} /></>}
          </li>
        ))}
      </ul>
    </div>
  );
});

function ShowAnyway({ state, title, onShow }: { state?: "saving" | "done" | "failed"; title: string; onShow(): void }) {
  if (state === "done") return <span className="t-meta text-match-text" role="status">Shown</span>;
  return <button type="button" className="linkbtn t-meta" aria-label={`Show anyway: ${title}`} disabled={state === "saving"} onClick={onShow}>{state === "failed" ? "Retry" : "Show anyway"}</button>;
}

/** A removed job's card, beside its blip: the reason in two words and the one action. */
function RemovedCard({ b, x, y, state, onShow, onClose }: { b: Blip; x: number; y: number; state?: "saving" | "done" | "failed"; onShow(): void; onClose(): void }) {
  return (
    <div className="live-card" role="dialog" aria-label={`Removed: ${b.title}`} style={{ transform: `translate(${Math.round(x + 12)}px, ${Math.round(y - 8)}px)` }}>
      <b className="t-tab block">{b.title}</b>
      <span className="t-meta block">{b.company}</span>
      <span className="pill fault t-label mt-1 inline-block">{reasonOf(b.ev?.rule)}</span>
      <div className="mt-1 flex items-center gap-2">
        <ShowAnyway state={state} title={b.title} onShow={onShow} />
        <button type="button" className="linkbtn t-meta" aria-label="Close" onClick={onClose}>×</button>
      </div>
    </div>
  );
}

/** How many jobs reach each node (ingest, embedder, router, matcher, you). Ingest, embedder and router count only
 *  what arrived today, which no dial changes; the matcher and You also count today's picks delivered earlier, so a
 *  drag moves only those (final-5 R4: Today and Ingest fell from 14 to 13 as a pick left the list). */
export function settle(blips: Blip[]): number[] {
  const n = [0, 0, 0, 0, 0];
  for (const b of blips) { const s = stopOf(b.fate); for (let k = b.today ? 0 : 3; k <= s; k++) n[k]++; }
  return n;
}

function dotOf(b: Blip, t0: number): Dot {
  const stop = stopOf(b.fate);
  return { b, t0, stop, reached: -1, legs: b.legs.slice(0, stop).map(legMs) };
}

function readColors(): Colors {
  const s = getComputedStyle(document.documentElement), v = (k: string) => s.getPropertyValue(k).trim();
  return { active: v("--active"), match: v("--match"), ink: v("--ink"), soft: v("--ink-soft"), faint: v("--ink-faint"), line: v("--line-mid"), lineSoft: v("--line-soft"), panel: v("--panel"), text: v("--font-text"), data: v("--font-data") };
}

interface RadarGeo { cx: number; cy: number; R: number }
/** The radar fills the stage's height, centred; the figures have their own column beside the stage. */
function radarGeo(w: number, h: number): RadarGeo {
  const R = Math.max(20, Math.min(h / 2 - 22, w / 2 - 70));
  return { cx: w / 2, cy: h / 2, R };
}
const blipXY = (g: RadarGeo, b: Blip): [number, number] => [g.cx + Math.sin(b.angle) * b.r * g.R, g.cy - Math.cos(b.angle) * b.r * g.R];

/** Rings, sector lines and the family names: painted once per size and theme, then copied each frame. */
function radarStill(g: RadarGeo, c: Colors, dpr: number): HTMLCanvasElement {
  const cv = document.createElement("canvas");
  const w = Math.ceil((g.cx + g.R + 90) * dpr), h = Math.ceil((g.cy * 2) * dpr);
  cv.width = Math.max(w, 1); cv.height = Math.max(h, 1);
  const x = cv.getContext("2d")!;
  x.scale(dpr, dpr);
  x.lineWidth = 1;
  for (const k of [0.25, 0.75, 1]) { x.strokeStyle = c.lineSoft; x.beginPath(); x.arc(g.cx, g.cy, g.R * k, 0, TAU); x.stroke(); }
  // The bar: the one ring in the hue.
  x.strokeStyle = c.active; x.globalAlpha = 0.55; x.setLineDash([3, 4]);
  x.beginPath(); x.arc(g.cx, g.cy, g.R * BAR_RING, 0, TAU); x.stroke();
  x.setLineDash([]); x.globalAlpha = 1;
  const n = FAMILIES.length, step = TAU / n;
  x.strokeStyle = c.lineSoft;
  for (let i = 0; i < n; i++) {
    const a = i * step;
    x.beginPath(); x.moveTo(g.cx, g.cy); x.lineTo(g.cx + Math.sin(a) * g.R, g.cy - Math.cos(a) * g.R); x.stroke();
  }
  x.fillStyle = c.soft;
  x.font = `500 11px ${c.text}`;
  x.textBaseline = "middle";
  for (let i = 0; i < n; i++) {
    const a = (i + 0.5) * step, rx = g.cx + Math.sin(a) * (g.R + 12), ry = g.cy - Math.cos(a) * (g.R + 12);
    const s = Math.sin(a);
    x.textAlign = Math.abs(s) < 0.2 ? "center" : s > 0 ? "left" : "right";
    x.fillText(FAMILIES[i].label.toUpperCase(), rx, ry);
  }
  x.fillStyle = c.active; x.font = `500 10px ${c.data}`; x.textAlign = "left";
  x.fillText("bar", g.cx + 4, g.cy - g.R * BAR_RING - 6);
  return cv;
}

/** The sweep's fading wedge, painted once; each frame only rotates it. */
function sweepWedge(R: number, c: Colors, dpr: number): HTMLCanvasElement {
  const cv = document.createElement("canvas");
  const s = Math.max(1, Math.ceil(R * 2 * dpr));
  cv.width = s; cv.height = s;
  const x = cv.getContext("2d")!;
  x.scale(dpr, dpr);
  // The leading edge points along +x (the loop rotates it); the tail trails 70 degrees behind it.
  const tail = (70 / 360) * TAU;
  const grad = x.createConicGradient(-tail, R, R);
  grad.addColorStop(0, "transparent");
  grad.addColorStop(tail / TAU, hexA(c.active, 0.22));
  grad.addColorStop(tail / TAU + 0.0001, "transparent");
  x.fillStyle = grad;
  x.beginPath(); x.moveTo(R, R); x.arc(R, R, R, -tail, 0); x.closePath(); x.fill();
  x.strokeStyle = c.active; x.lineWidth = 1.5;
  x.beginPath(); x.moveTo(R, R); x.lineTo(2 * R, R); x.stroke();
  return cv;
}

/** Each blip glows as the sweep passes and fades over the turn (radar phosphor). A blip is first seen when the sweep
 *  reaches it; a new arrival rings out for GLOW_MS. */
function drawBlips(x: CanvasRenderingContext2D, g: RadarGeo, blips: Blip[], sweep: number, elapsed: number, now: number, glows: Map<string, number>, hover: Blip | null, c: Colors, reduce: boolean) {
  const turned = elapsed / TURN_MS * TAU;
  for (const b of blips) {
    if (!reduce && b.angle > turned && !glows.has(b.id)) continue; // not swept yet
    const since = reduce ? 0 : (sweep - b.angle + TAU) % TAU;
    const fade = reduce ? 1 : 0.28 + 0.72 * (1 - since / TAU) ** 2.5;
    const [bx, by] = blipXY(g, b);
    const color = b.fate === "removed" ? c.faint : b.fate === "below" ? c.soft : b.fate === "picked" ? c.match : c.active;
    const size = b.fate === "removed" ? 2.5 : b.fate === "below" ? 3 : 4.5;
    x.globalAlpha = fade;
    // Removed: a faint hollow ring outside the bar, so it reads as cut rather than as a weak fit.
    if (b.fate === "removed") { x.strokeStyle = color; x.lineWidth = 1.25; x.beginPath(); x.arc(bx, by, 3.5, 0, TAU); x.stroke(); }
    else { x.fillStyle = color; x.beginPath(); x.arc(bx, by, size, 0, TAU); x.fill(); }
    const born = glows.get(b.id);
    if (born !== undefined) {
      const k = (now - born) / GLOW_MS;
      if (k >= 1) { glows.delete(b.id); continue; }
      x.globalAlpha = (1 - k) * 0.9;
      x.strokeStyle = color; x.lineWidth = 1.5;
      x.beginPath(); x.arc(bx, by, 4 + k * 22, 0, TAU); x.stroke();
      x.globalAlpha = (1 - k) * 0.35;
      x.beginPath(); x.arc(bx, by, 7, 0, TAU); x.fill();
    }
  }
  if (hover) {
    const [bx, by] = blipXY(g, hover);
    x.globalAlpha = 1; x.strokeStyle = c.ink; x.lineWidth = 1.5;
    x.beginPath(); x.arc(bx, by, 7, 0, TAU); x.stroke();
  }
  x.globalAlpha = 1;
}

/** Nodes across the dock; each dot runs its real hops (squeezed by legMs) and ticks the counter of each node it reaches. */
function drawPipeline(x: CanvasRenderingContext2D, w: number, h: number, d: { dots: Dot[]; settled: number[]; lastMs: (number | null)[] }, now: number, c: Colors) {
  const y = Math.round(h * 0.52), xs = pipeXs(w);
  // Move the dots first, so the counters drawn below already include this frame's arrivals.
  const live: Dot[] = [];
  const pos: [number, number, string][] = [];
  for (const dot of d.dots) {
    let t = now - dot.t0;
    if (t < 0) { live.push(dot); continue; }
    if (dot.reached < 0) dot.reached = 0;
    let i = 0;
    while (i < dot.legs.length && t >= dot.legs[i]) {
      t -= dot.legs[i]; i++;
      if (dot.reached < i) { dot.reached = i; const real = dot.b.legs[i - 1]; if (real !== null) d.lastMs[i - 1] = real; }
    }
    const color = dot.b.fate === "removed" ? c.faint : dot.b.fate === "below" ? c.soft : dot.b.fate === "picked" ? c.match : c.active;
    if (i >= dot.legs.length) {
      // Arrived at its last node: a short settle, then gone.
      if (t < 260) { pos.push([xs[dot.stop], y, color]); live.push(dot); }
      continue;
    }
    const k = t / dot.legs[i], e = k < 0.5 ? 2 * k * k : 1 - (-2 * k + 2) ** 2 / 2;
    pos.push([xs[i] + (xs[i + 1] - xs[i]) * e, y, color]);
    live.push(dot);
  }
  d.dots = live;
  // Today's totals, less what a live arrival has yet to reach, so a new job ticks each node up as it passes.
  const counts = d.settled.slice();
  for (const dot of live) if (dot.live) for (let k = Math.max(0, dot.reached + 1); k <= dot.stop; k++) counts[k]--;
  // The per-hop times of the newest dot through it; the wire, rings and names are in pipeStill.
  x.textAlign = "center"; x.textBaseline = "alphabetic";
  x.font = `500 12px ${c.data}`; x.fillStyle = c.soft;
  for (let i = 0; i < d.lastMs.length; i++) {
    const v = d.lastMs[i];
    x.fillText(v === null ? "–" : msText(v), (xs[i] + xs[i + 1]) / 2, y - 10);
  }
  for (const [px, py, col] of pos) {
    x.fillStyle = col; x.globalAlpha = 1;
    x.beginPath(); x.arc(px, py, 4, 0, TAU); x.fill();
  }
  x.globalAlpha = 1;
  // The count under each node, in fixed-width figures.
  x.fillStyle = c.ink; x.font = `600 22px ${c.data}`;
  for (let i = 0; i < xs.length; i++) x.fillText(counts[i].toLocaleString("en-US"), xs[i], y + 40);
}

const pipeXs = (w: number) => { const pad = 56; return NODES.map((_, i) => pad + ((w - 2 * pad) * i) / (NODES.length - 1)); };

/** The pipeline's wire, node rings and names, painted once per size and theme. Also shapes the per-frame fonts
 *  (hop times, counts) once here, so the first frame after a switch doesn't pay for it. */
function pipeStill(w: number, h: number, c: Colors, dpr: number): HTMLCanvasElement {
  const cv = document.createElement("canvas");
  cv.width = Math.max(1, Math.ceil(w * dpr)); cv.height = Math.max(1, Math.ceil(h * dpr));
  const x = cv.getContext("2d")!;
  x.scale(dpr, dpr);
  const y = Math.round(h * 0.52), xs = pipeXs(w);
  x.strokeStyle = c.line; x.lineWidth = 2;
  x.beginPath(); x.moveTo(xs[0], y); x.lineTo(xs[xs.length - 1], y); x.stroke();
  x.textAlign = "center"; x.textBaseline = "alphabetic";
  for (let i = 0; i < xs.length; i++) {
    x.fillStyle = c.panel; x.strokeStyle = i === xs.length - 1 ? c.match : c.active; x.lineWidth = 2;
    x.beginPath(); x.arc(xs[i], y, 9, 0, TAU); x.fill(); x.stroke();
    x.fillStyle = c.soft; x.font = `600 11px ${c.text}`;
    x.fillText(NODES[i].toUpperCase(), xs[i], y - 34);
  }
  x.font = `500 12px ${c.data}`; x.measureText("0123456789 ms s.–");
  x.font = `600 22px ${c.data}`; x.measureText("0123456789,");
  return cv;
}

/** "#1f5fe0" at an alpha, for gradient stops (CSS colours here are hex). */
function hexA(hex: string, a: number): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex);
  if (!m) return hex;
  const n = parseInt(m[1], 16);
  return `rgba(${n >> 16}, ${(n >> 8) & 255}, ${n & 255}, ${a})`;
}
