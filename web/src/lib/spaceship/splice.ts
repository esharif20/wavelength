// Cover v4 A1: a pass that continues the letter must never repeat it. The tailor asks the model to continue from
// exactly where the text stops, but a model (or a cached stop keyed loosely) sometimes starts the letter, or the
// half sentence at the anchor, again; appended as is, the owner read "I am writing to ... Deployed I am writing to
// ... Deployed Engineer position". This guard holds back the first words of a pass only while they could still be
// such a restart, then drops the repeated words. It compares at sentence starts only, so a continuation that merely
// shares a common word with the letter is passed through at once.

const WORD = /\S+/g

const wordsOf = (s: string) => s.match(WORD) ?? []

/** Word indexes in `words` where a sentence starts (0, and after a word ending in . ! or ?). */
function sentenceStarts(words: string[]) {
  const out = [0]
  words.forEach((w, i) => { if (/[.!?]["')\]]*$/.test(w) && i + 1 < words.length) out.push(i + 1) })
  return out
}

/** `s` with its first `n` words removed (the whitespace before the next word is kept). */
function dropWords(s: string, n: number) {
  if (n <= 0) return s
  let seen = 0
  for (const m of s.matchAll(WORD)) if (++seen === n) return s.slice(m.index! + m[0].length)
  return ""
}

/** The fewest words a restart of the anchor's sentence must repeat to be dropped: shorter overlaps are coincidence. */
const MIN_OVERLAP = 3

/**
 * How many leading words of `incoming` repeat the letter `prefix`, or null while that cannot be told yet (the words so
 * far are still a start of one of the letter's sentences). `final`: the pass has ended, so decide on what there is.
 */
export function repeatedWords(prefix: string, incoming: string, final: boolean): number | null {
  const pw = wordsOf(prefix), bw = wordsOf(incoming)
  // A chunk may end inside a word: until the pass ends, only whole words are compared.
  if (!final && !/\s$/.test(incoming)) bw.pop()
  if (!pw.length) return 0
  if (!bw.length) return final ? 0 : null
  // Earliest sentence start first: an echo of the whole letter outranks a restart of its last sentence.
  for (const s of sentenceStarts(pw)) {
    const tail = pw.slice(s)
    const n = Math.min(tail.length, bw.length)
    let same = true
    for (let i = 0; i < n && same; i++) same = tail[i] === bw[i]
    if (!same) continue
    if (bw.length < tail.length) {
      // Still inside the repeat: wait for more, unless the pass ended (then all of it was a repeat).
      if (final) return bw.length >= Math.min(MIN_OVERLAP, tail.length) ? bw.length : 0
      return null
    }
    if (s === 0 || tail.length >= MIN_OVERLAP) return tail.length
  }
  return 0
}

/** One pass's guard: `push` each chunk and emit what it returns; `end` returns what was still held when the pass ended. */
export function createSplice(prefix: string) {
  let held = ""
  let decided = !prefix.trim()
  return {
    push(chunk: string): string {
      if (decided) return chunk
      held += chunk
      const n = repeatedWords(prefix, held, false)
      if (n === null) return ""
      decided = true
      const out = dropWords(held, n)
      held = ""
      return out
    },
    end(): string {
      if (decided) return ""
      decided = true
      const out = dropWords(held, repeatedWords(prefix, held, true) ?? 0)
      held = ""
      return out
    },
  }
}
