import { useState } from "react";
import { ROLE_LABEL, roleType, type RoleType } from "../../lib/roletype";

/** Stable hue per company name, so the same company is the same colour on every page. */
function hue(name: string): number {
  let h = 0;
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return h % 360;
}
const initials = (name: string) => {
  const w = name.trim().split(/\s+/).filter(Boolean);
  return ((w[0]?.[0] ?? "?") + (w.length > 1 ? w[1][0] : "")).toUpperCase();
};

/**
 * Company logo where the posting's own source sent one, else a coloured monogram. The logo is loaded only from
 * the URL the source gave: no logo lookup service is ever asked, so no company name leaves the browser. A logo
 * that fails to load falls back to the monogram.
 */
export function CompanyMark({ name, logo, size = 24 }: { name: string; logo?: string | null; size?: number }) {
  const [bad, setBad] = useState(false);
  const box = { width: size, height: size, fontSize: Math.max(13, Math.round(size * 0.42)) };
  if (logo && !bad && /^https:\/\//.test(logo)) {
    return <img src={logo} alt="" width={size} height={size} loading="lazy" referrerPolicy="no-referrer" onError={() => setBad(true)}
      className="company-mark shrink-0 bg-panel object-contain" style={box} />;
  }
  const h = hue(name);
  return (
    <span aria-hidden="true" className="company-mark t-label shrink-0"
      style={{ ...box, background: `hsl(${h} 55% 92%)`, color: `hsl(${h} 60% 26%)`, boxShadow: `inset 0 0 0 1px hsl(${h} 45% 78%)` }}>
      {initials(name)}
    </span>
  );
}

const SOURCE_LABEL: Record<string, string> = {
  greenhouse: "Greenhouse", lever: "Lever", ashby: "Ashby", workable: "Workable", hn_hiring: "HN Hiring", paste: "Added by you",
};
/** Where the posting came from, as a short drawn mark with its name for hover and screen readers. */
export function SourceMark({ source, compact }: { source?: string; compact?: boolean }) {
  if (!source || source === "signals") return null;
  const label = SOURCE_LABEL[source] ?? source;
  return (
    <span className="source-mark t-label" title={`Found on ${label}`}>
      <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        {source === "paste" ? <path d="M12 5v14M5 12h14" /> : <><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18" /></>}
      </svg>
      <span className={compact ? "sr-only" : undefined}>{compact ? `Found on ${label}` : label}</span>
    </span>
  );
}

/** The kind of role a title is: internship, placement, graduate, junior. Nothing is drawn for "no level stated". */
export function RoleBadge({ title, seniority }: { title: string; seniority?: string | null }) {
  const t = roleType(title, seniority);
  if (t === "unstated") return null;
  const label = t === "experienced" ? "Experienced" : ROLE_LABEL[t as RoleType];
  return <span className="pill below t-label" title="Level read from the job title">{label}</span>;
}

export type MatchLevel = "strong" | "good" | "stretch" | "below";
/** Plain match words from the score against your bar. The numbers stay in the row beside it. */
export function matchLevel(score: number, bar: number): MatchLevel {
  const gap = score - bar;
  return gap >= 0.1 ? "strong" : gap >= 0 ? "good" : gap >= -0.08 ? "stretch" : "below";
}
export const MATCH_TEXT: Record<MatchLevel, string> = { strong: "Strong", good: "Good", stretch: "Stretch", below: "Below your bar" };
export function MatchBadge({ score, bar }: { score: number; bar: number }) {
  const l = matchLevel(score, bar);
  return <span className={`pill t-label ${l === "strong" || l === "good" ? "match" : l === "stretch" ? "warn" : "below"}`}>{MATCH_TEXT[l]}</span>;
}
