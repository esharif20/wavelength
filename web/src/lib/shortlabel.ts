/**
 * One rule for every short label (radar spokes, chips, axes): at most three words, taken from the source text as
 * written, never cut mid-word. The same window rule as the cover axes (tailor axes.py, and the sample's copy in
 * jobstore): the window of one to three words with the most content words (five letters or more, or a capitalised
 * name) that no sibling text uses, shortest first, never starting or ending on a short lowercase joint ("and", "of").
 * The full text belongs in a tooltip and the accessible name.
 */
export const LABEL_WORDS = 3;

export function shortLabel(text: string, others: string[] = []): string {
  const shared = new Set(others.flatMap((o) => o.toLowerCase().match(/[a-z0-9+#]+/g) ?? []));
  const w = text.match(/[A-Za-z0-9][\w+#./-]*/g) ?? [];
  if (w.length <= LABEL_WORDS && !/[(),;:]/.test(text) && text.trim().length <= 28) return cap(text.trim());
  const joint = (x: string) => x.length <= 3 && x === x.toLowerCase();
  const content = (x: string) => (x.length >= 5 || /^[A-Z]/.test(x) && x.length > 1) && !shared.has(x.toLowerCase());
  let best: string[] = w.slice(0, 1), score = -1;
  for (let n = 1; n <= LABEL_WORDS; n++) {
    for (let k = 0; k + n <= w.length; k++) {
      const win = w.slice(k, k + n);
      if (joint(win[0]!) || joint(win[n - 1]!)) continue;
      const sc = win.filter(content).length;
      if (sc > score + 0.75) { best = win; score = sc; }
    }
  }
  return cap(best.join(" "));
}

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
