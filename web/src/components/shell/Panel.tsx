import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

/** A framed panel: `<section aria-labelledby>` with a 44px header (title left, actions right). */
export function Panel({ title, note, actions, className, children, area, titleId, headClass, drawer }: {
  title: ReactNode; actions?: ReactNode; className?: string; children: ReactNode; area?: string; titleId?: string; headClass?: string;
  /** A remark that belongs to the title (the sample flag), kept beside it so it never reads as one of the actions. */
  note?: ReactNode;
  /** May fold into a drawer: where the layout says so (index.css, .panel-drawer), the panel slides in from the right
   *  edge behind a handle instead of taking a column. Elsewhere the handle and the close button are not shown. */
  drawer?: string;
}) {
  const auto = useId();
  const id = titleId ?? auto;
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLElement>(null);
  const handle = useRef<HTMLButtonElement>(null);
  // Closing hands focus back to the handle, so it never stays inside a panel that has slid out of view.
  // The handle is hidden while the drawer is open, so it can take focus only once the close has rendered.
  const close = () => {
    const inside = ref.current?.contains(document.activeElement);
    setOpen(false);
    if (inside) requestAnimationFrame(() => handle.current?.focus());
  };
  const closeRef = useRef(close);
  closeRef.current = close;
  useEffect(() => {
    if (!open) return;
    const key = (e: globalThis.KeyboardEvent) => { if (e.key === "Escape") closeRef.current(); };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, [open]);
  return (
    <>
      {drawer && (
        <button ref={handle} type="button" className={`drawer-handle t-tab ${area ?? ""}-handle`} aria-expanded={open} aria-controls={`${id}-panel`}
          onClick={() => { setOpen(!open); if (!open) requestAnimationFrame(() => ref.current?.focus()); }}>{drawer}</button>
      )}
      <section ref={ref} id={drawer ? `${id}-panel` : undefined} tabIndex={drawer ? -1 : undefined} aria-labelledby={id}
        className={`panel ${area ?? ""} ${drawer ? `panel-drawer${open ? " is-open" : ""}` : ""} ${className ?? ""}`}>
        <div className={`panel-head ${headClass ?? ""}`}>
          <h2 id={id} className="t-panel">{title}</h2>
          {note && <span className="ml-2 shrink-0">{note}</span>}
          {actions && <div className="ml-auto flex min-w-0 items-center gap-2">{actions}</div>}
          {drawer && <button type="button" className={`drawer-close btn ghost t-tab ${actions ? "" : "ml-auto"}`} onClick={close} aria-label={`Close ${drawer}`}>×</button>}
        </div>
        {children}
      </section>
    </>
  );
}

export interface TabDef<T extends string> { id: T; label: ReactNode; disabled?: boolean }

/**
 * APG tablist: roving tabIndex, Left/Right/Home/End, aria-controls to the panel. `variant` picks the
 * segmented (stage) or underline (details) look. Render the panel with `tabPanelProps(prefix, id)`.
 */
export function Tabs<T extends string>({ tabs, value, onChange, label, idPrefix, variant = "seg", className }: {
  tabs: TabDef<T>[]; value: T; onChange(v: T): void; label: string; idPrefix: string; variant?: "seg" | "line"; className?: string;
}) {
  const refs = useRef(new Map<T, HTMLButtonElement>());
  const enabled = tabs.filter((t) => !t.disabled);
  const key = (e: KeyboardEvent) => {
    const i = enabled.findIndex((t) => t.id === value);
    const to = e.key === "ArrowRight" ? enabled[(i + 1) % enabled.length]
      : e.key === "ArrowLeft" ? enabled[(i - 1 + enabled.length) % enabled.length]
      : e.key === "Home" ? enabled[0] : e.key === "End" ? enabled[enabled.length - 1] : null;
    if (!to) return;
    e.preventDefault();
    onChange(to.id);
    refs.current.get(to.id)?.focus();
  };
  return (
    <div role="tablist" aria-label={label} className={`${variant === "seg" ? "segtabs" : "linetabs"} ${className ?? ""}`} onKeyDown={key}>
      {tabs.map((t) => (
        <button
          key={t.id} ref={(el) => { if (el) refs.current.set(t.id, el); }}
          type="button" role="tab" id={`${idPrefix}-tab-${t.id}`} aria-controls={`${idPrefix}-panel-${t.id}`}
          aria-selected={t.id === value} tabIndex={t.id === value ? 0 : -1} disabled={t.disabled}
          onClick={() => onChange(t.id)} className="t-tab"
        >{t.label}</button>
      ))}
    </div>
  );
}

export const tabPanelProps = (prefix: string, id: string) => ({
  role: "tabpanel" as const, id: `${prefix}-panel-${id}`, "aria-labelledby": `${prefix}-tab-${id}`,
});

/** The stage's drawing surface: PE's isometric grid (62.354 x 36), stroke --grid. Decorative. */
export function IsoGrid() {
  const id = useId().replace(/:/g, "");
  return (
    <svg className="pointer-events-none absolute inset-0 h-full w-full" aria-hidden="true">
      <defs>
        <pattern id={id} width="62.354" height="36" patternUnits="userSpaceOnUse">
          <path d="M0 0L62.354 36M62.354 0L0 36M0 18L31.177 0M31.177 36L62.354 18M0 18L31.177 36M31.177 0L62.354 18" stroke="var(--grid)" strokeWidth="1" fill="none" />
        </pattern>
      </defs>
      <rect width="100%" height="100%" fill={`url(#${id})`} />
    </svg>
  );
}

/** A meta line saying the values next to it are sample, not measured. Used wherever demo data is not exported. */
export function SampleNote({ children }: { children?: ReactNode }) {
  return <span className="pill warn t-label" title="These values were not measured">{children ?? "Sample, not measured"}</span>;
}
