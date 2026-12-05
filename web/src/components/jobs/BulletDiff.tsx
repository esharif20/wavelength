import { memo } from "react";

export type Piece = { text: string; kind: "same" | "del" | "ins" };

const norm = (w: string) => w.toLowerCase().replace(/[^\p{L}\p{N}%+#]/gu, "");

/**
 * A word diff of two versions of a bullet (longest common subsequence on words, compared without case or
 * punctuation). Bullets run to about 40 words, so the table is at most a few thousand cells.
 */
export function wordDiff(from: string, to: string): Piece[] {
  const a = from.split(/\s+/).filter(Boolean), b = to.split(/\s+/).filter(Boolean);
  const na = a.map(norm), nb = b.map(norm);
  const m = a.length, n = b.length;
  const L: Uint16Array[] = Array.from({ length: m + 1 }, () => new Uint16Array(n + 1));
  for (let i = m - 1; i >= 0; i--) for (let j = n - 1; j >= 0; j--) L[i][j] = na[i] === nb[j] ? L[i + 1][j + 1] + 1 : Math.max(L[i + 1][j], L[i][j + 1]);
  const out: Piece[] = [];
  const push = (text: string, kind: Piece["kind"]) => {
    const last = out[out.length - 1];
    if (last && last.kind === kind) last.text += " " + text; else out.push({ text, kind });
  };
  let i = 0, j = 0;
  while (i < m && j < n) {
    if (na[i] === nb[j]) { push(b[j], "same"); i++; j++; }
    else if (L[i + 1][j] >= L[i][j + 1]) push(a[i++], "del");
    else push(b[j++], "ins");
  }
  while (i < m) push(a[i++], "del");
  while (j < n) push(b[j++], "ins");
  return out;
}

const DEL: React.CSSProperties = { color: "var(--fault-text)", textDecorationLine: "line-through", textDecorationColor: "var(--fault)", textDecorationThickness: "1.5px" };
const INS: React.CSSProperties = { color: "var(--match-text)", textDecorationLine: "underline", textDecorationColor: "var(--match)", textDecorationThickness: "2px", textUnderlineOffset: "3px", background: "none" };

/**
 * The bullet as one line of text: removed words struck through in red, added words underlined in green.
 * Screen readers get the new version as plain text; the marks are for the eye.
 */
export const BulletDiff = memo(function BulletDiff({ from, to, className, animate }: { from: string; to: string; className?: string; animate?: boolean }) {
  const pieces = from === to ? [{ text: to, kind: "same" as const }] : wordDiff(from, to);
  return (
    <span className={className}>
      <span aria-hidden="true">
        {pieces.map((p, k) => (
          <span key={k}>
            {k > 0 && " "}
            {p.kind === "del" ? <del style={DEL} className={animate ? "tv3-wordout" : undefined}>{p.text}</del> : p.kind === "ins" ? <ins style={animate ? { ...INS, animationDelay: `${Math.min(k, 12) * 45}ms` } : INS} className={animate ? "tv3-wordin" : undefined}>{p.text}</ins> : p.text}
          </span>
        ))}
      </span>
      <span className="sr-only">{to}</span>
    </span>
  );
});
