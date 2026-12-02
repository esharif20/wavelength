import { useEffect, useRef } from "react";
import type { Delivery } from "../lib/types";

/** FLIP reorder: rows that moved slide from their old position, so matches visibly rise and fall. */
function useFlip(keys: string[]) {
  const nodes = useRef(new Map<string, HTMLElement>());
  const prev = useRef(new Map<string, number>());
  useEffect(() => {
    const reduce = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    const next = new Map<string, number>();
    nodes.current.forEach((el, k) => next.set(k, el.getBoundingClientRect().top));
    if (!reduce) {
      next.forEach((top, k) => {
        const was = prev.current.get(k);
        const el = nodes.current.get(k);
        if (was === undefined || !el || was === top) return;
        el.animate?.(
          [{ transform: `translateY(${was - top}px)` }, { transform: "none" }],
          { duration: 300, easing: "cubic-bezier(.16,1,.3,1)" },
        );
      });
    }
    prev.current = next;
  }, [keys.join("|")]); // eslint-disable-line react-hooks/exhaustive-deps
  return (k: string) => (el: HTMLElement | null) => {
    if (el) nodes.current.set(k, el);
    else nodes.current.delete(k);
  };
}

export function Feed({
  deliveries, selectedId, onSelect, state,
}: {
  deliveries: Delivery[];
  selectedId: string | null;
  onSelect(id: string): void;
  state: "loading" | "ready" | "error";
}) {
  const ref = useFlip(deliveries.map((d) => d.id));
  if (state === "error") return <p className="p-4 text-fault">The feed connection failed. Retrying when you reload.</p>;
  if (deliveries.length === 0)
    return (
      <p className="p-4 text-soft">
        {state === "loading" ? "Connecting to the feed." : "No deliveries yet. Matches appear here when an Event scores at or above your threshold."}
      </p>
    );
  return (
    <ul className="m-0 list-none p-0" aria-label="Feed">
      {deliveries.map((d) => {
        const sel = d.id === selectedId;
        return (
          <li key={d.id} ref={ref(d.id)}>
            <button
              type="button"
              aria-pressed={sel}
              onClick={() => onSelect(d.id)}
              className={`grid w-full grid-cols-[1fr_auto] gap-x-3 border-0 px-4 py-3 text-left ${sel ? "bg-sunken" : "bg-transparent hover:bg-sunken/60"}`}
            >
              <span className="font-medium leading-snug">{d.event.title}</span>
              <span className="num text-sm text-match-strong" title={`threshold ${d.threshold.toFixed(2)}`}>{d.score.toFixed(2)}</span>
              <span className="text-sm text-soft">{d.event.source} · {new Date(d.event.published_at).toLocaleDateString()}</span>
              <span aria-hidden className="relative mt-1 h-1 self-center bg-sunken">
                <span className="absolute inset-y-0 left-0 bg-match" style={{ width: `${Math.max(0, Math.min(1, d.score)) * 100}%` }} />
                <span className="absolute -inset-y-0.5 w-px bg-ink" style={{ left: `${d.threshold * 100}%` }} />
              </span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}
