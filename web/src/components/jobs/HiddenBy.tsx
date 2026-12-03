const WHY: Record<string, string> = { avoid: "your avoid list", interest: "your interests", eligibility: "your eligibility answers" };
/** "Hidden by your avoid list (3)": what the api left out of the list, counted. `hidden_by` is {reason: count}; a rule name reads as "your rule: name". */
export function HiddenBy({ by }: { by?: Record<string, number> }) {
  const rows = Object.entries(by ?? {}).filter(([, n]) => n > 0);
  if (!rows.length) return null;
  return (
    <p className="t-meta m-0 px-4 py-2" role="status" data-testid="hidden-by">
      {rows.map(([why, n], i) => <span key={why}>{i > 0 && " · "}Hidden by {WHY[why] ?? `your rule: ${why.replace(/_/g, " ")}`} ({n})</span>)}
    </p>
  );
}
