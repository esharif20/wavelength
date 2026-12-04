import { Help } from "../bits/Help";
import { useId, useState } from "react";
import { useJobs } from "./JobRadar";
import type { Eligibility, EligibilityBand, EligibilityCheck, Pay, Verdict } from "../../lib/jobtypes";

export const BAND_LABEL: Record<EligibilityBand, string> = { eligible: "Eligible", have_a_chance: "Have a chance", blocked: "Blocked", not_checked: "Not checked" };
const BAND_CLASS: Record<EligibilityBand, string> = { eligible: "match", have_a_chance: "warn", blocked: "fault", not_checked: "below" };

/** The one sentence under a band: the ad's own words, never a percentage. */
export function bandQuote(e: Eligibility): string | null {
  if (e.band === "blocked") return e.blocker?.quote ?? null;
  const c = (e.checks ?? []).find((x) => x.status === "unmet") ?? (e.checks ?? []).find((x) => x.status === "unknown");
  return c?.quote ?? null;
}

/** A small badge on a job card. Nothing for a job the api did not check. */
export function BandBadge({ e }: { e: Eligibility | undefined }) {
  if (!e || e.band === "not_checked") return null;
  return <span className={`pill ${BAND_CLASS[e.band]} t-label`} title={bandQuote(e) ?? undefined}>{BAND_LABEL[e.band]}</span>;
}

const STATUS: Record<EligibilityCheck["status"], string> = { met: "Met", unmet: "Not met", unknown: "Not checked" };

/** Why panel: the band, the quoted sentence that decides it, and each stated requirement held against your answers. */
export function EligibilityBlock({ e, onAbout }: { e: Eligibility | undefined; onAbout?: () => void }) {
  if (!e) return null;
  // The sentence that decides the band is quoted once, up top; the list below holds the rest.
  const decides = e.band === "blocked" || e.band === "have_a_chance";
  const q = decides ? bandQuote(e) : null;
  const checks = (e.checks ?? []).filter((c) => !(q && c.quote === q));
  const unchecked = (e.checks ?? []).some((c) => c.status === "unknown");
  return (
    <div className="flex flex-col gap-1" data-testid="eligibility">
      <span className="t-eyebrow">Can you apply</span>
      {/* The band is the answer; the sentence behind it sits behind "?" (owner: far less text). */}
      <p className="t-body m-0"><span className={`pill ${BAND_CLASS[e.band]} t-label`}>{BAND_LABEL[e.band]}</span>
        <Help label={BAND_LABEL[e.band]}>{e.band === "blocked" ? "The ad states a must-have your answers don't meet." : e.band === "have_a_chance" ? "Something the ad asks for is just out of reach; it may still be worth a try." : e.band === "eligible" ? "Nothing the ad states rules you out." : (e.checks?.length ? "Your answers don't yet cover what the ad states." : "The ad states nothing we could check.")}</Help></p>
      {q && <blockquote className="t-meta m-0 border-l-2 pl-2" style={{ borderColor: "var(--line)" }}>“{q}”</blockquote>}
      {checks.length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-1 p-0" aria-label="What the ad states">
          {checks.map((c, i) => <li key={i} className="t-meta"><span className="text-ink-strong">{STATUS[c.status]}</span>{c.essential ? "" : " (nice to have)"}: “{c.quote}”</li>)}
        </ul>
      )}
      {unchecked && onAbout && <p className="t-meta m-0"><button type="button" className="linkbtn" onClick={onAbout}>Answer in About you</button></p>}
    </div>
  );
}

const KEY = "wl.jobs.hideBlocked";
/** The owner's own choice, off by default and remembered: fold the jobs the ads say you can't apply to. `shown` are the ones they asked to see anyway. */
export function useHideBlocked() {
  const [hide, setHide] = useState(() => { try { return localStorage.getItem(KEY) === "1"; } catch { return false; } });
  const [shown, setShown] = useState<Set<string>>(new Set());
  const set = (v: boolean) => { setHide(v); try { localStorage.setItem(KEY, v ? "1" : "0"); } catch { /* private mode */ } };
  const isBlocked = (x: { event_id: string; eligibility?: Eligibility }) => hide && x.eligibility?.band === "blocked" && !shown.has(x.event_id);
  return { hide, set, isBlocked, show: (id: string) => setShown((s) => new Set(s).add(id)) };
}

export function HideBlockedToggle({ on, onChange }: { on: boolean; onChange(v: boolean): void }) {
  const id = useId();
  return (
    <div className="flex items-center gap-2">
      <input id={id} type="checkbox" checked={on} onChange={(e) => onChange(e.target.checked)} />
      <label htmlFor={id} className="t-body">Hide jobs I can't apply to</label>
    </div>
  );
}

interface Blocked { event_id: string; title: string; company?: { name: string } | string | null; eligibility?: Eligibility }

/** The fold the hidden jobs go to: counted, each with the ad's own sentence and "Show anyway" (POST /labels), which also brings it back into the list. */
export function CantApply({ items, onShow }: { items: Blocked[]; onShow(id: string): void }) {
  const { api } = useJobs();
  const [open, setOpen] = useState(false);
  const [state, setState] = useState<Record<string, "saving" | "failed">>({});
  if (!items.length) return null;
  const go = (id: string) => {
    setState((s) => ({ ...s, [id]: "saving" }));
    api.label(id, "show_anyway").then(() => onShow(id), () => setState((s) => ({ ...s, [id]: "failed" })));
  };
  return (
    <>
      <button type="button" className="group-row-btn t-tab mt-3" aria-expanded={open} aria-controls="cant-apply" onClick={() => setOpen(!open)}>
        <span aria-hidden="true" className={`inline-block transition-transform ${open ? "rotate-90" : ""}`}>›</span> Can't apply ({items.length})
      </button>
      {open && (
        <ul id="cant-apply" className="m-0 flex list-none flex-col gap-2 p-0 px-4 py-2" aria-label="Can't apply">
          {items.map((x) => (
            <li key={x.event_id} className="flex flex-col gap-1">
              <span className="t-body text-ink-strong">{x.title}<span className="t-meta"> · {typeof x.company === "string" ? x.company : x.company?.name}</span></span>
              {x.eligibility?.blocker && <span className="t-meta">“{x.eligibility.blocker.quote}”</span>}
              <button type="button" className="linkbtn t-meta self-start" disabled={state[x.event_id] === "saving"} onClick={() => go(x.event_id)}>
                {state[x.event_id] === "failed" ? "Couldn't save. Try again" : "Show anyway"}</button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

const SYM: Record<string, string> = { GBP: "£", USD: "$", EUR: "€" };
const PERIOD: Record<string, string> = { month: "a month", week: "a week", day: "a day", hour: "an hour" };
/** "£32–38k" for yearly pay, "£15–18 an hour" otherwise; "up to £40k" or "from £30k" when only one end is stated; null when there is none. The k sits once on the high end when both ends are thousands. */
export function payText(p: Pay | undefined): string | null {
  if (!p || (p.min == null && p.max == null)) return null;
  const sym = SYM[p.currency ?? "GBP"] ?? `${p.currency} `;
  const big = (n: number) => n >= 10000;
  const k = (n: number) => `${Math.round(n / 1000)}`;
  const f = (n: number) => (big(n) ? `${sym}${k(n)}k` : `${sym}${n}`);
  let range: string;
  if (p.min != null && p.max != null && p.min !== p.max) range = big(p.min) && big(p.max) ? `${sym}${k(p.min)}–${k(p.max)}k` : `${f(p.min)}–${f(p.max).replace(sym, "")}`;
  else if (p.min == null) range = `up to ${f(p.max!)}`;
  // A min alone is a floor ("from £30k") in a layered record; older records used it for a single figure.
  else if (p.max == null && p.layer) range = `from ${f(p.min)}`;
  else range = f(p.min);
  return `${p.layer === "estimated" ? "~" : ""}${range} ${PERIOD[p.period ?? "year"] ?? ""}`.trim();
}

/** Stated pay as text; an estimate adds an "est." badge whose title names what it rests on. */
export function PayLabel({ pay }: { pay?: Pay }) {
  const text = payText(pay);
  if (!text) return null;
  if (pay?.layer !== "estimated") return <span className="flex-none">{text}</span>;
  const basis = pay.source === "ashe" ? "ONS ASHE (Open Government Licence v3.0)" : `${pay.n ?? 0} similar postings with stated pay`;
  return (
    <span className="flex-none" title={`Estimated ${text.replace("~", "")}: 20th to 80th percentile of ${basis}`}>
      {text} <span className="rounded-sm border border-rule px-1 text-[0.85em]">est.</span>
    </span>
  );
}

/** Pay as stated, else "pay not stated" (only when the api says it checked: pay_stated false). Skills you want to learn that the job uses. */
export function VerdictNotes({ verdict, pay, clip }: { verdict?: Verdict; pay?: Pay; clip?: boolean }) {
  const stated = payText(pay);
  const learn = verdict?.learn ?? [];
  if (!stated && verdict?.pay_stated !== false && !learn.length) return null;
  return (
    <span className={`t-meta flex items-center gap-x-3 gap-y-1 ${clip ? "min-w-0 max-w-full flex-nowrap" : "flex-wrap"}`}>
      {stated ? <PayLabel pay={pay} /> : verdict?.pay_stated === false ? <span className="flex-none">pay not stated</span> : null}
      {learn.length > 0 && <span className={clip ? "min-w-0 truncate" : undefined} title={clip ? `uses ${learn.join(", ")}, which you want to learn` : undefined}>uses {learn.join(", ")}, which you want to learn</span>}
    </span>
  );
}
