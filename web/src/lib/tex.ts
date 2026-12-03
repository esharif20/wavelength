// Reading bullet lines out of a Jake's-style CV and putting new text back. Text only: TeX is never run here.
import type { Bullet } from "./jobtypes";

const ITEM = /^(\s*\\resumeItem\{)(.*)(\}\s*)$/;
const PLAIN_ITEM = /^(\s*\\item\s+)(.+?)(\s*)$/;

/** LaTeX bullet source -> the plain text the parser stores (escapes resolved, simple macros unwrapped). */
export function texToText(t: string): string {
  return t
    .replace(/\\textbf\{([^}]*)\}|\\emph\{([^}]*)\}|\\textit\{([^}]*)\}/g, "$1$2$3")
    .replace(/\\([%&$#_])/g, "$1")
    .replace(/[{}]/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

/** Plain text -> safe LaTeX for a bullet: specials escaped, so a rewrite can never add a command. */
export function textToTex(t: string): string {
  return t.replace(/\\/g, "\\textbackslash{}").replace(/([%&$#_{}])/g, "\\$1").replace(/~/g, "\\textasciitilde{}").replace(/\^/g, "\\textasciicircum{}");
}

const norm = (s: string) => s.toLowerCase().replace(/\s+/g, " ").trim();

/** 12 hex of a cheap string hash; stable per bullet text (the api uses sha1, so ids only match within one source). */
export function bulletId(text: string): string {
  let h1 = 0x811c9dc5, h2 = 0x01000193;
  for (const ch of norm(text)) {
    h1 = Math.imul(h1 ^ ch.charCodeAt(0), 16777619) >>> 0;
    h2 = Math.imul(h2 + ch.charCodeAt(0), 2246822519) >>> 0;
  }
  return (h1.toString(16).padStart(8, "0") + h2.toString(16).padStart(8, "0")).slice(0, 12);
}

/** Bullets grouped by the last \section; skills sections are not bullets. */
export function parseBullets(tex: string): Bullet[] {
  const out: Bullet[] = [];
  let section = "Experience";
  for (const line of tex.split("\n")) {
    const sec = /\\section\*?\{([^}]*)\}/.exec(line);
    if (sec) { section = sec[1]; continue; }
    const m = ITEM.exec(line) ?? PLAIN_ITEM.exec(line);
    if (m && !/skill/i.test(section)) {
      const text = texToText(m[2]);
      if (text.length > 12) out.push({ id: bulletId(text), section, text });
    }
  }
  return out;
}

export interface SourceLine { n: number; text: string; bullet?: string; changed?: boolean }

/**
 * The CV source with chosen rewrites substituted. A line is matched to a bullet by its plain text, so only
 * bullet text changes; every other byte of the owner's .tex stays as written.
 */
export function substitute(tex: string, originals: Record<string, string>, replace: Record<string, string>): SourceLine[] {
  const byText = new Map(Object.entries(originals).map(([id, t]) => [norm(t), id]));
  return tex.split("\n").map((line, i) => {
    const m = ITEM.exec(line) ?? PLAIN_ITEM.exec(line);
    const id = m ? byText.get(norm(texToText(m[2]))) : undefined;
    if (!m || !id) return { n: i + 1, text: line };
    const next = replace[id];
    return next === undefined ? { n: i + 1, text: line, bullet: id } : { n: i + 1, text: m[1] + textToTex(next) + m[3], bullet: id, changed: true };
  });
}

/** When the .tex itself is not available: bullet lines only, in Jake's macros, grouped by section. */
export function bulletsAsTex(bullets: Bullet[]): string {
  const out: string[] = [];
  let sec = "";
  for (const b of bullets) {
    if (b.section !== sec) { if (sec) out.push("  \\resumeItemListEnd", ""); sec = b.section; out.push(`\\section{${sec}}`, "  \\resumeItemListStart"); }
    out.push(`    \\resumeItem{${textToTex(b.text)}}`);
  }
  if (sec) out.push("  \\resumeItemListEnd");
  return out.join("\n");
}
