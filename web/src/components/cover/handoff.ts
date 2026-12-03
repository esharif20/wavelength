import type { Dials } from "../../lib/cover";
import type { JobEvent } from "../../lib/jobtypes";
import type { Concept, Weights } from "../../lib/types";
import { spokeId } from "../../lib/spider";

/** Requirements drawn on the cover spider; the three tone spokes come after them. */
export const COVER_REQS = 5;
export const TONE = [
  { id: "technical", name: "Technical", more: "Give more technical detail: name the tools and numbers from the CV.", less: "Keep it plain: fewer tool names and figures." },
  { id: "warm", name: "Warm", more: "Make it warmer and more personal.", less: "Keep it formal." },
  { id: "concise", name: "Concise", more: "Keep it short: two short paragraphs.", less: "Take room for a fuller letter: three paragraphs." },
] as const;

/** JR-52 spider spokes: the job's top requirements (shared with the Tailor spider) plus tone. */
export function coverSpokes(job: JobEvent): Concept[] {
  const reqs = (job.requirements ?? []).slice(0, COVER_REQS).map((r, i) => ({ id: spokeId(i), name: r.length > 28 ? `${r.slice(0, 26)}…` : r, description: r, max_weight: 1 }));
  return [...reqs, ...TONE.map((t) => ({ id: t.id, name: t.name, description: t.more, max_weight: 1 }))];
}

const strength = (w: number) => (Math.abs(w) >= 0.6 ? "strongly " : "");

/**
 * The packet's instruction block from the saved prompt and the spider. Pure and local: a drag rewrites it with
 * no request. Spokes at rest add nothing, so an untouched spider leaves the owner's prompt as it is.
 */
export function instructionBlock(prompt: string, w: Weights, job: JobEvent): string {
  const lines: string[] = [];
  (job.requirements ?? []).slice(0, COVER_REQS)
    .map((r, i) => ({ r, v: w[spokeId(i)] ?? 0 }))
    .filter((x) => Math.abs(x.v) >= 0.05)
    .sort((a, b) => b.v - a.v)
    .forEach(({ r, v }) => lines.push(v > 0 ? `- ${strength(v)}emphasise: ${r}` : `- ${strength(v)}play down: ${r}`));
  for (const t of TONE) {
    const v = w[t.id] ?? 0;
    if (Math.abs(v) >= 0.05) lines.push(`- ${v > 0 ? t.more : t.less}`);
  }
  const base = prompt.trim() || DEFAULT_PROMPT;
  return lines.length ? `${base}\n\nFor this job:\n${lines.join("\n")}` : base;
}

/** The in-app writer's dials from the tone spokes (0.5 at rest); requirement spokes do not move them. */
export function toneDials(w: Weights): Dials {
  const c = (x: number) => Math.round(Math.max(0, Math.min(1, x)) * 100) / 100;
  return { warmth: c(0.5 + (w.warm ?? 0) / 2), technical: c(0.5 + (w.technical ?? 0) / 2), length: c(0.5 - (w.concise ?? 0) / 2) };
}

export const sameDials = (a: Dials, b: Dials) => a.warmth === b.warmth && a.technical === b.technical && a.length === b.length;

/** Used when the owner has not saved a prompt of their own yet. */
export const DEFAULT_PROMPT =
  "Write a cover letter for this job from my CV. Use only facts from my CV and the job ad; do not invent employers, numbers or skills. "
  + "Match the tone and length of my example letter, but take none of its facts. Under 300 words.";

const list = (xs?: string[]) => (xs ?? []).filter(Boolean).map((x) => `- ${x}`).join("\n");

/**
 * JR-52 hand-off: one packet for the owner's own Claude or ChatGPT. Built in the browser from what the page
 * already holds (saved prompt, example letter, CV source, the job and what we hold on the company); nothing
 * goes through our servers. Sections are fenced so the model can tell instructions from data.
 */
export function buildPacket(o: { prompt: string; example: string; cv: string; job: JobEvent; held?: string[]; weights?: Weights }): string {
  const j = o.job;
  const ad = [
    `Title: ${j.title}`,
    j.company?.name && `Company: ${j.company.name}`,
    j.location?.raw && `Location: ${j.location.raw}`,
    j.url && `Link: ${j.url}`,
    j.requirements?.length && `Requirements:\n${list(j.requirements)}`,
    j.responsibilities?.length && `Responsibilities:\n${list(j.responsibilities)}`,
    j.skills?.length && `Skills: ${j.skills.join(", ")}`,
  ].filter(Boolean).join("\n");
  const parts = [
    `## Instructions\n${instructionBlock(o.prompt, o.weights ?? {}, o.job)}`,
    o.example.trim() && `## Example letter (style only; none of its facts apply)\n<example>\n${o.example.trim()}\n</example>`,
    `## My CV\n<cv>\n${o.cv.trim()}\n</cv>`,
    `## The job\n<job>\n${ad}\n</job>`,
    o.held?.length && `## What we hold on the company\n${list(o.held)}`,
  ];
  return parts.filter(Boolean).join("\n\n") + "\n";
}

/** What we hold on the company: facts already on the job, not research. */
export function heldFacts(j: JobEvent): string[] {
  const out: string[] = [];
  if (j.ats?.type) out.push(`Hires through ${j.ats.type} (board ${j.ats.slug})`);
  if (j.sponsor === true) out.push("Listed as a visa sponsor");
  if (j.remote && j.remote !== "unknown") out.push(`Remote: ${j.remote}`);
  if (j.seniority && j.seniority !== "unknown") out.push(`Level: ${j.seniority}`);
  return out;
}

const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

/** Paragraphs as <p>, line breaks inside one as <br>, so a paste into Google Docs keeps the layout. */
export function letterHtml(text: string): string {
  return text.replace(/\r/g, "").split(/\n{2,}/).map((p) => p.trim()).filter(Boolean)
    .map((p) => `<p>${esc(p).replace(/\n/g, "<br>")}</p>`).join("");
}

export const docCopyUrl = (id: string) => `https://docs.google.com/document/d/${encodeURIComponent(id)}/copy`;

/** Copies text, and HTML too where the browser allows it (Docs keeps paragraphs from text/html). */
export async function copy(text: string, html?: string): Promise<void> {
  if (html && typeof ClipboardItem !== "undefined" && navigator.clipboard?.write) {
    await navigator.clipboard.write([new ClipboardItem({
      "text/html": new Blob([html], { type: "text/html" }),
      "text/plain": new Blob([text], { type: "text/plain" }),
    })]);
    return;
  }
  await navigator.clipboard.writeText(text);
}
