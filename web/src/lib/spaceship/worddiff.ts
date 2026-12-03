// Wavelength's (not Spaceship's): the scrubber's live diff. A word-level longest common subsequence between the
// sentence's current ending and a variant; at most a few dozen words a side, so the O(n*m) table is tiny.

export type DiffPart = { kind: "same" | "del" | "ins"; text: string }

export function wordDiff(from: string, to: string): DiffPart[] {
  const a = from.trim().split(/\s+/).filter(Boolean)
  const b = to.trim().split(/\s+/).filter(Boolean)
  const n = a.length, m = b.length
  const lcs: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0))
  for (let i = n - 1; i >= 0; i--)
    for (let j = m - 1; j >= 0; j--)
      lcs[i][j] = a[i] === b[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1])
  const out: DiffPart[] = []
  const push = (kind: DiffPart["kind"], word: string) => {
    const last = out[out.length - 1]
    if (last?.kind === kind) last.text += " " + word
    else out.push({ kind, text: word })
  }
  let i = 0, j = 0
  while (i < n && j < m) {
    if (a[i] === b[j]) { push("same", a[i]); i++; j++ }
    else if (lcs[i + 1][j] >= lcs[i][j + 1]) push("del", a[i++])
    else push("ins", b[j++])
  }
  while (i < n) push("del", a[i++])
  while (j < m) push("ins", b[j++])
  return out
}
