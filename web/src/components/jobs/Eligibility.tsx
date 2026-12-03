import type { Eligibility, EligibilityBand, EligibilityCheck } from "../../lib/jobtypes";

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
      <span className="t-label">Can you apply</span>
      <p className="t-body m-0"><span className={`pill ${BAND_CLASS[e.band]} t-label mr-2`}>{BAND_LABEL[e.band]}</span>
        {e.band === "blocked" ? "The ad states a must-have your answers don't meet." : e.band === "have_a_chance" ? "Something the ad asks for is just out of reach; it may still be worth a try." : e.band === "eligible" ? "Nothing the ad states rules you out." : (e.checks?.length ? "Your answers don't yet cover what the ad states." : "The ad states nothing we could check.")}</p>
      {q && <blockquote className="t-meta m-0 border-l-2 pl-2" style={{ borderColor: "var(--line)" }}>“{q}”</blockquote>}
      {checks.length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-1 p-0" aria-label="What the ad states">
          {checks.map((c, i) => <li key={i} className="t-meta"><span className="text-ink-strong">{STATUS[c.status]}</span>{c.essential ? "" : " (nice to have)"}: “{c.quote}”</li>)}
        </ul>
      )}
      {unchecked && onAbout && <p className="t-meta m-0">Some of this isn't checked because it isn't answered yet. <button type="button" className="linkbtn" onClick={onAbout}>Answer it under About you</button></p>}
    </div>
  );
}
