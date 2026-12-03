import type { JobEvent } from "../../lib/jobtypes";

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
export function buildPacket(o: { prompt: string; example: string; cv: string; job: JobEvent; held?: string[] }): string {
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
    `## Instructions\n${o.prompt.trim() || DEFAULT_PROMPT}`,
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
