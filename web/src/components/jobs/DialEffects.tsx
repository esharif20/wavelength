import { useEffect, useState } from "react";
import { measureWhenIdle, type DialEffect } from "../../lib/dialeffect";
import { basisOf, dialConcepts } from "../../lib/live";
import type { OwnSpoke } from "../../lib/jobtypes";
import { useJobs } from "./JobRadar";

/** Measured lists, for the session, by saved weights and dials: reopening the menu costs nothing until a commit. */
const measured = new Map<string, DialEffect[]>();
/** How long the popover must stay open before the inbox is read for measuring. */
const OPEN_MS = 400;

/**
 * Spaceship S4, inside the "Add a dial" popover: which of your dials would change your top 10 most, measured from the
 * dots the inbox already sends (lib/dialeffect), never asked of a model. It reads the saved weights, so it is
 * re-measured after each commit and never during a drag; the work runs in idle slices of at most 8 ms.
 */
export function DialEffects({ own }: { own: OwnSpoke[] }) {
  const { api, profile } = useJobs();
  const weights = profile.state === "ready" ? profile.data.weights : null;
  const dials = dialConcepts(own);
  const key = JSON.stringify([weights, dials.map((d) => d.id)]);
  const [list, setList] = useState<DialEffect[] | null>(() => measured.get(key) ?? null);
  const [off, setOff] = useState(false);

  useEffect(() => {
    if (!weights) return;
    const hit = measured.get(key);
    if (hit) { setList(hit); return; }
    setList(null);
    let cancel = () => {}, live = true;
    // The popover also mounts for a moment while the stage first lays out; only one that stays open is worth the
    // inbox read (and its measuring).
    const wait = window.setTimeout(() => api.inbox().then((inbox) => {
      const top = inbox.top, below = inbox.below.items;
      const basis = basisOf(inbox.spoke_ids, inbox.dots, [...top, ...below], inbox.mix);
      if (!live) return;
      if (!basis) { setOff(true); return; }
      const ids = new Set(basis.ids);
      cancel = measureWhenIdle({ top, below, basis, weights, candidates: dials.filter((d) => ids.has(d.id)).map((d) => ({ id: d.id, max: d.max_weight })) },
        (r) => { measured.set(key, r); if (live) setList(r); });
    }, () => { if (live) setOff(true); }), OPEN_MS);
    return () => { live = false; window.clearTimeout(wait); cancel(); };
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps

  if (off) return null;
  const name = (id: string) => dials.find((d) => d.id === id)?.name ?? id;
  const shown = (list ?? []).filter((e) => e.moved > 0).slice(0, 5);
  return (
    <section aria-label="Dials that would change your top 10" className="flex flex-col gap-1">
      <h3 className="t-label m-0">Most effect on your top 10</h3>
      {list === null ? <p className="t-meta m-0" aria-live="polite">Measuring your dials…</p>
        : shown.length === 0 ? <p className="t-meta m-0">None of your dials would change your top 10 much from here. A new phrase might.</p>
        : (
          <ol className="dial-effects m-0 list-none p-0">
            {shown.map((e) => (
              <li key={e.id} className="flex items-baseline gap-2">
                <span className="dial-effect-bar" aria-hidden="true"><b style={{ transform: `scaleX(${e.moved / 10})` }} /></span>
                <span className="t-body min-w-0 flex-1 truncate">{name(e.id)}</span>
                <span className="t-meta flex-none">{e.dir > 0 ? "turned up" : "turned down"}, moves {e.moved} of 10</span>
              </li>
            ))}
          </ol>
        )}
      {shown.length > 0 && <p className="t-meta m-0">Measured on your list, no model. Drag that dial on the radar to try it.</p>}
    </section>
  );
}
