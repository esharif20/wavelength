// Sample-mode stand-in for the api's verdict.Assess (JR-60): the ad's stated must-haves held against the owner's facts.
import type { Eligibility, EligibilityBand, EligibilityCheck, Facts } from "./jobtypes";

const DEGREE = { degree: 1, bachelor: 1, master: 2, phd: 3 } as Record<string, number>;
const CLASS = { "2:2": 1, "2:1": 2, first: 3 } as Record<string, number>;

/** The sample postings' stated requirements, picked by title. */
export function statedFor(title: string, country = "gb"): Omit<EligibilityCheck, "status">[] {
  const t = title.toLowerCase();
  if (t.includes("graduate")) return [
    { kind: "degree", value: "bachelor", subject: "computer science or a related subject", essential: true, quote: "You have, or are about to complete, a degree in computer science or a related subject." },
    { kind: "degree_class", value: "2:1", essential: true, quote: "A 2:1 or above is required." },
  ];
  if (t.includes("senior") || t.includes("staff") || t.includes("principal")) return [{ kind: "years", value: "7", essential: true, quote: "7+ years of professional engineering experience." }];
  if (t.includes("backend")) return [{ kind: "years", value: "3", essential: true, quote: "At least 3 years of experience building backend services." }, { kind: "right_to_work", value: country, essential: true, quote: "You must have the right to work in the UK." }];
  if (t.includes("platform") || t.includes("infrastructure") || t.includes("site reliability")) return [{ kind: "years", value: "1", essential: true, quote: "1 year of experience running services in production." }];
  if (t.includes("machine learning")) return [{ kind: "degree", value: "master", subject: "a quantitative subject", essential: false, quote: "A master's degree is preferred." }];
  return [];
}

function status(s: Omit<EligibilityCheck, "status">, f: Facts): EligibilityCheck["status"] {
  switch (s.kind) {
    case "years": return f.years_experience === null ? "unknown" : f.years_experience >= Number(s.value) ? "met" : "unmet";
    case "degree": return !f.degree_level ? "unknown" : (DEGREE[f.degree_level] ?? 0) >= (DEGREE[s.value] ?? 1) ? "met" : "unmet";
    case "degree_class": return !f.degree_class ? "unknown" : (CLASS[f.degree_class] ?? 0) >= (CLASS[s.value] ?? 0) ? "met" : "unmet";
    case "right_to_work": return f.right_to_work === null ? "unknown" : f.right_to_work.includes(s.value || "gb") ? "met" : "unmet";
    default: return "unknown";
  }
}

export function assess(stated: Omit<EligibilityCheck, "status">[], f: Facts): Eligibility {
  if (!stated.length) return { band: "not_checked" };
  const checks = stated.map((s) => ({ ...s, status: status(s, f) }));
  // An ad asking one year is open to a graduate with internships: that is "have a chance", never a block (as in the api).
  const blocker = checks.find((c) => c.status === "unmet" && c.essential && !(c.kind === "years" && c.value === "1"));
  let band: EligibilityBand = blocker ? "blocked" : "eligible";
  if (!blocker && checks.some((c) => c.status === "unmet" || (c.kind === "years" && c.essential && c.value === "1" && c.status !== "met"))) band = "have_a_chance";
  if (band === "eligible" && checks.every((c) => c.status === "unknown")) band = "not_checked";
  return { band, checks, ...(blocker ? { blocker } : {}) };
}
