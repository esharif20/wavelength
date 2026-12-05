// Research v2: what the web search found about the company, by section, each fact with its sources. "Use in letter"
// hands the fact to the existing aim path (the picked sentence is rewritten around it); nothing here calls a model.
import { useState } from "react";
import type { CompanyFact } from "../../lib/jobtypes";
import { sounds as cues } from "../../lib/spaceship/sounds";

export const SECTION_LABEL: Record<string, string> = {
  work: "Work", industry: "Industry", competitors: "Competitors", culture: "Culture and values",
  community: "Community and impact", news: "Recent news", role: "Role context",
};
const ORDER = Object.keys(SECTION_LABEL);

const xOf = (el: Element | null) => { const r = el?.getBoundingClientRect(); return r && r.width ? r.left + r.width / 2 + scrollX : innerWidth / 2; };

export function CompanyBrief({ facts, canUse, onUse }: { facts: CompanyFact[]; canUse: boolean; onUse(index: number): void }) {
  const [open, setOpen] = useState<string | null>(null);
  const by = new Map<string, { f: CompanyFact; i: number }[]>();
  facts.forEach((f, i) => { const s = f.section ?? "work"; by.set(s, [...(by.get(s) ?? []), { f, i }]); });
  const secs = [...by.keys()].sort((a, b) => ORDER.indexOf(a) - ORDER.indexOf(b));
  if (secs.length === 0) return null;
  return (
    <section className="ov sp-brief" aria-label="Company brief">
      <h3 className="ov-eyebrow m-0">Company brief · <span className="tabular-nums">{facts.length}</span> facts in <span className="tabular-nums">{secs.length}</span> sections</h3>
      {secs.map((s) => {
        const on = open === s;
        return (
          <div key={s} className="brief-sec">
            <button type="button" className="linkbtn t-tab brief-head" aria-expanded={on}
              onClick={(e) => { (on ? cues.unlock : cues.lock)(xOf(e.currentTarget)); setOpen(on ? null : s); }}>
              {SECTION_LABEL[s] ?? s} <span className="pill below tabular-nums">{by.get(s)!.length}</span>
            </button>
            <div className="expand" data-open={on}>
              <ul className="m-0 flex list-none flex-col gap-2 p-0" hidden={!on}>
                {by.get(s)!.map(({ f, i }) => (
                  <li key={i} className="t-meta brief-fact">
                    <span>{f.text}</span>
                    <span className="brief-src">
                      {f.sources.map((src, k) => <a key={k} className="sp-source t-meta" href={src.url} target="_blank" rel="noopener noreferrer">{src.title}</a>)}
                    </span>
                    <button type="button" className="linkbtn t-meta" disabled={!canUse}
                      title={canUse ? undefined : "Pick a sentence in the letter first"}
                      aria-label={`Use in letter: ${f.text}`}
                      onClick={(e) => { cues.boxHop(xOf(e.currentTarget)); onUse(i); }}>Use in letter</button>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        );
      })}
    </section>
  );
}
