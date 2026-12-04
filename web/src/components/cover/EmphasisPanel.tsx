// Cover v4 F emphasis: each emphasis as a quiet row: its gist (the span on hover), its licence, three strength dots,
// a pin, remove, and a meter per paragraph with a tick at the target its weight aims for. No model call here: the
// meters come from the embedder once the letter rests.
import { TARGET, effective, faded, licence, weightOf, type Emphasis } from "../../lib/coveremphasis";

export function EmphasisPanel({ list, meters, onStrength, onPin, onRemove }: {
  list: Emphasis[];
  meters: number[][] | null;
  onStrength(id: string, s: number): void;
  onPin(id: string): void;
  onRemove(id: string): void;
}) {
  return (
    <section className="ov flex flex-col gap-3" aria-label="Emphasis">
      <h3 className="ov-eyebrow m-0">Emphasis · {list.length}</h3>
      <ul className="m-0 flex list-none flex-col gap-3 p-0">
        {list.map((e, k) => {
          const w = weightOf(e), row = meters?.[k] ?? [];
          return (
            <li key={e.id} className="flex flex-col gap-1" data-faded={faded(e) || undefined} style={faded(e) ? { opacity: 0.55 } : undefined}>
              <div className="flex flex-wrap items-baseline gap-2">
                <span className="ov-text" title={e.span}>{e.gist}</span>
                <span className={`pill ${licence(e) === "fact" ? "match" : "warn"}`} title={licence(e) === "fact" ? "From your CV or letter: the letter may state it." : "From the ad or research: the letter shows understanding, never claims it."}>{licence(e)}</span>
                <span className="t-meta">{faded(e) ? "faded" : w}</span>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <span role="group" aria-label={`Strength of ${e.gist}`} className="flex gap-1">
                  {[1, 2, 3].map((s) => (
                    <button key={s} type="button" className="linkbtn t-meta" aria-pressed={e.strength >= s} aria-label={`Strength ${s}`}
                      onClick={() => onStrength(e.id, s)}>{effective(e) >= s - 0.5 ? "●" : "○"}</button>
                  ))}
                </span>
                <button type="button" className="linkbtn t-meta" aria-pressed={e.pinned} onClick={() => onPin(e.id)}>{e.pinned ? "Pinned" : "Pin"}</button>
                <button type="button" className="linkbtn t-meta" aria-label={`Remove ${e.gist}`} onClick={() => onRemove(e.id)}>Remove</button>
              </div>
              {row.length > 0 && (
                <div className="flex gap-1" aria-label={`Where the letter carries ${e.gist}`}>
                  {row.map((m, i) => (
                    <span key={i} className="sp-meter" title={`Paragraph ${i + 1}: ${Math.round(m * 100)}% (target ${Math.round(TARGET[w] * 100)}%)`}
                      role="meter" aria-label={`Paragraph ${i + 1}`} aria-valuemin={0} aria-valuemax={1} aria-valuenow={m}
                      style={{ position: "relative", display: "inline-block", width: 28, height: 4, background: "var(--line, #ddd)" }}>
                      <span style={{ position: "absolute", inset: 0, width: `${Math.round(m * 100)}%`, background: m >= TARGET[w] ? "var(--ok, #2a7)" : "var(--accent, #36c)" }} />
                      <span aria-hidden="true" style={{ position: "absolute", top: -2, bottom: -2, left: `${Math.round(TARGET[w] * 100)}%`, width: 1, background: "currentColor" }} />
                    </span>
                  ))}
                </div>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
