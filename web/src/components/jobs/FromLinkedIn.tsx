import { useState } from "react";
import { age } from "../../lib/jobs";
import type { InboxItem } from "../../lib/jobtypes";

/** How many LinkedIn alert jobs show before the "+N more" fold. */
export const SHOWN = 5;

/** The inbox's from_linkedin group (JR-37): alert jobs below the bar, best first. */
export const fromLinkedIn = (data: unknown): InboxItem[] =>
  [...((data as { from_linkedin?: { items?: InboxItem[] } } | null)?.from_linkedin?.items ?? [])].sort((a, b) => b.score - a.score);

/**
 * LinkedIn alert jobs that passed your rules but not your bar. They sit
 * outside the daily cap and never buzz the phone; a board posting of the
 * same job that clears the bar moves it into the picks.
 */
export function FromLinkedIn({ items, current, onSelect, onHover }: { items: InboxItem[]; current?: string; onSelect(id: string): void; onHover?(it: InboxItem | null): void }) {
  const [open, setOpen] = useState(false);
  if (items.length === 0) return null;
  const shown = open ? items : items.slice(0, SHOWN);
  const rest = items.length - SHOWN;
  return (
    <section aria-labelledby="from-linkedin-h">
      <h3 id="from-linkedin-h" className="t-tab m-0 px-4 pb-1 pt-3">From LinkedIn ({items.length})</h3>
      <p className="t-meta m-0 px-4 pb-2">From your alert emails, below your bar. Not counted in the daily cap, never pushed.</p>
      <ol className="m-0 list-none p-0" aria-label="From LinkedIn">
        {shown.map((it) => (
          <li key={it.event_id} className="border-b" style={{ borderColor: "var(--line-soft)" }} onMouseEnter={() => onHover?.(it)} onMouseLeave={() => onHover?.(null)}>
            <button type="button" aria-pressed={current === it.event_id} onFocus={() => onHover?.(it)} onBlur={() => onHover?.(null)} onClick={() => onSelect(it.event_id)}
              className={`delivery-row block w-full border-0 px-4 py-3 text-left ${current === it.event_id ? "is-on" : ""}`}>
              <span className="t-meta flex gap-2"><span className="font-semibold text-ink">{it.event.company?.name}</span><span>{age(it.event.published_at)}</span></span>
              <span className="t-body clamp-2 mt-1 font-semibold text-ink-strong">{it.event.title}</span>
              <span className="mt-1 flex flex-wrap items-center gap-2">
                <span className="t-data text-soft">{it.score.toFixed(2)}</span>
                <span className="t-meta">below the bar {it.threshold.toFixed(2)}</span>
              </span>
            </button>
          </li>
        ))}
      </ol>
      {rest > 0 && (
        <button type="button" className="group-row-btn t-tab" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? "Show fewer" : `+${rest} more`}
        </button>
      )}
    </section>
  );
}
