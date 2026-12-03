import { memo, useEffect, useState, type RefObject } from "react";
import type { CoverState } from "../../lib/cover";
import { litOf, SEGMENTS, withContrast } from "../../lib/meter";
import { PIN_MIN } from "../../lib/pins";

type Focus = { sentence: number } | { req: number } | null;
const NEAR_ROWS = 5;
const HIGHLIGHT = "cover-focus";

/**
 * Spaceship S1, the focus rail. Pointing at a sentence lights 10-step meters for the CV bullets it draws on (bge
 * nearest) and the requirements it addresses; pointing at a requirement chip names the sentences that address it and
 * shades them (CSS Highlight API, where the browser has it). The hover lives here, caught by one delegated listener on
 * `area`, so a hover re-renders this rail only, never the streaming note. Rows are fixed in number, so nothing below
 * moves when the focus changes.
 */
export const FocusRail = memo(function FocusRail({ area, draws, requirements }: {
  area: RefObject<HTMLElement | null>; draws: CoverState["draws"]; requirements: string[];
}) {
  const [focus, setFocus] = useState<Focus>(null);
  useEffect(() => {
    const el = area.current;
    if (!el) return;
    const over = (e: Event) => {
      const t = e.target as Element | null;
      const s = t?.closest?.("[data-sentence]"), p = t?.closest?.("[data-pin]");
      const next: Focus = s ? { sentence: Number(s.getAttribute("data-sentence")) } : p ? { req: Number(p.getAttribute("data-pin")) } : null;
      setFocus((f) => (JSON.stringify(f) === JSON.stringify(next) ? f : next));
    };
    const out = (e: PointerEvent) => { if (!el.contains(e.relatedTarget as Node | null)) setFocus(null); };
    el.addEventListener("pointerover", over);
    el.addEventListener("pointerleave", out);
    return () => { el.removeEventListener("pointerover", over); el.removeEventListener("pointerleave", out); };
  }, [area]);

  const addressedBy = (r: number) => Object.entries(draws ?? {})
    .filter(([, d]) => (d.reqs?.[r] ?? 0) >= PIN_MIN).map(([k]) => Number(k)).sort((a, b) => a - b);

  // Shade the sentences a pointed-at requirement is addressed by. Only where the Highlight API exists; the rail says
  // the same in words either way.
  const shade = focus && "req" in focus ? addressedBy(focus.req).join(",") : "";
  useEffect(() => {
    const hl = (globalThis as { CSS?: { highlights?: Map<string, unknown> } }).CSS?.highlights;
    const H = (globalThis as { Highlight?: new (...r: Range[]) => unknown }).Highlight;
    if (!hl || !H) return;
    const ranges = shade ? shade.split(",").flatMap((i) => {
      const n = area.current?.querySelector(`[data-sentence="${i}"]`);
      if (!n) return [];
      const r = document.createRange(); r.selectNodeContents(n); return [r];
    }) : [];
    if (ranges.length) hl.set(HIGHLIGHT, new H(...ranges)); else hl.delete(HIGHLIGHT);
    return () => { hl.delete(HIGHLIGHT); };
  }, [shade, area]);

  const d = focus && "sentence" in focus ? draws?.[focus.sentence] : undefined;
  const near = (d?.near ?? []).slice(0, NEAR_ROWS);
  const nearLit = withContrast(near.map((n) => n.score)).map(litOf);
  const reqLit = d?.reqs ? withContrast(d.reqs).map(litOf) : [];
  const head = !focus ? "Point at a sentence or a requirement"
    : "sentence" in focus ? `Sentence ${focus.sentence + 1}`
    : (() => { const by = addressedBy(focus.req); return `${requirements[focus.req]}: ${by.length ? `sentence${by.length > 1 ? "s" : ""} ${by.map((i) => i + 1).join(", ")}` : "no sentence addresses it yet"}`; })();

  return (
    <section aria-label="What this sentence draws on" className="focus-rail">
      <p className="t-meta m-0" aria-live="polite">{head}</p>
      <div className="focus-rail-cols">
        <div>
          <h3 className="t-label m-0">Draws on</h3>
          <ul aria-label="Draws on" className="m-0 list-none p-0">
            {Array.from({ length: NEAR_ROWS }, (_, k) => (
              <Row key={k} lit={nearLit[k] ?? 0} score={near[k]?.score} text={near[k] ? (near[k].text ?? near[k].bullet_id) : ""} />
            ))}
          </ul>
        </div>
        <div>
          <h3 className="t-label m-0">Addresses</h3>
          <ul aria-label="Addresses" className="m-0 list-none p-0">
            {requirements.map((r, k) => <Row key={k} lit={reqLit[k] ?? 0} score={d?.reqs?.[k]} text={r} focused={!!focus && "req" in focus && focus.req === k} />)}
          </ul>
        </div>
      </div>
    </section>
  );
});

// Memoised: a hover changes a few rows' values, and only those re-render (the 6x CPU hover trace).
const Row = memo(function Row({ lit, score, text, focused }: { lit: number; score?: number; text: string; focused?: boolean }) {
  return (
    <li className="focus-row" data-focus={focused || undefined}>
      {/* One bar scaled to lit/10 under a segment overlay: one style change per row per hover, not ten. */}
      <span className="meter" aria-hidden="true" data-lit={lit}><b style={{ transform: `scaleX(${lit / SEGMENTS})` }} /></span>
      <span className="t-data focus-score">{score === undefined ? "" : score >= 1 ? "1.0" : score.toFixed(2).replace(/^0/, "")}</span>
      <span className="t-meta focus-text">{text}</span>
    </li>
  );
});
