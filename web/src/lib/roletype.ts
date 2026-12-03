/**
 * Role types (JR-51), restating libs/go/jobclass/roletype.go for the sample store and labels.
 * The api decides for real; this only has to agree on the sample jobs.
 */
export const ROLE_TYPES = ["internship", "placement", "graduate", "junior", "unstated"] as const;
export type RoleType = (typeof ROLE_TYPES)[number];
export const ROLE_LABEL: Record<RoleType, string> = { internship: "Internship", placement: "Placement", graduate: "Graduate", junior: "Junior", unstated: "No level stated" };

const SENIOR = /\b(senior|sr\.?|staff|principal|lead|head of|director|manager|vp|architect|distinguished)\b/i;
const RULES: [RegExp, RoleType][] = [
  [/\b(placements?|industrial (placement|year|trainee)|year in industry|sandwich|12[- ]month (intern\w*|student))\b/i, "placement"],
  [/\b(interns?|internships?|summer (analyst|associate|student)|spring (week|insight)|insight (week|day)|work experience|vacation scheme)\b/i, "internship"],
  [/\b(graduates?|grad|new grad|early careers?|entry[- ]level|trainee)\b/i, "graduate"],
  [/\b(junior|jr\.?)\b/i, "junior"],
];
const BY_TAG: Record<string, RoleType | "experienced"> = { intern: "internship", grad: "graduate", junior: "junior", mid: "experienced", senior: "experienced" };

export function roleType(title: string, seniority?: string | null): RoleType | "experienced" {
  if (SENIOR.test(title)) return "experienced";
  for (const [re, t] of RULES) if (re.test(title)) return t;
  return (seniority && BY_TAG[seniority]) || "unstated";
}
