import type { Concept, Delivery } from "./types";

export interface ContributionRow {
  key: string;
  label: string;
  value: number;
}

/** "base" first, then Concepts by absolute contribution. Zero contributions are kept so the bars add up on screen. */
export function contributionRows(
  contributions: Record<string, number>,
  concepts: Concept[],
): ContributionRow[] {
  const names = new Map(concepts.map((c) => [c.id, c.name]));
  const rows: ContributionRow[] = Object.entries(contributions)
    .filter(([k]) => k !== "base")
    .map(([k, v]) => ({ key: k, label: names.get(k) ?? k, value: v }))
    .sort((a, b) => Math.abs(b.value) - Math.abs(a.value));
  return [{ key: "base", label: "Subscription text", value: contributions["base"] ?? 0 }, ...rows];
}

export function contributionSum(contributions: Record<string, number>): number {
  return Object.values(contributions).reduce((s, v) => s + v, 0);
}

export function matchLine(d: Pick<Delivery, "score" | "threshold">): string {
  return `Matched ${d.score.toFixed(2)} ≥ threshold ${d.threshold.toFixed(2)}`;
}
