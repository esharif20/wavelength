import { coverEvents, coverSource, sseFrames } from "../lib/coverstream";
import { DEFAULT_DIALS, type CoverEvent } from "../lib/cover";

const body = (text: string, cut = 7) => new ReadableStream<Uint8Array>({
  start(c) { const b = new TextEncoder().encode(text); for (let i = 0; i < b.length; i += cut) c.enqueue(b.slice(i, i + cut)); c.close(); },
});
const all = async <T,>(it: AsyncIterable<T>) => { const out: T[] = []; for await (const x of it) out.push(x); return out; };

const SSE = [
  'event: chunk\ndata: {"text":"I built a Go service. ","para":0}\n\n',
  'event: chunk\ndata: {"text":"I ran Kubernetes.","para":0}\n\n',
  'event: check\ndata: {"para":0,"sentences":[{"text":"I built a Go service.","supported":true,"unsupported":[]},{"text":"I ran Kubernetes.","supported":false,"unsupported":["Kubernetes"]}]}\n\n',
  'event: chunk\ndata: {"text":"Thanks.","para":1}\n\n',
  "event: done\ndata: {}\n\n",
].join("");

describe("cover stream (JR-24 SSE to the CoverWriter)", () => {
  it("reads frames split across chunks and maps them to writer events", async () => {
    const ev = await all(coverEvents(sseFrames(body(SSE))));
    expect(ev.filter((e) => e.type === "token").map((e) => (e as { text: string }).text).join("")).toBe("I built a Go service. I ran Kubernetes.\n\nThanks.");
    expect(ev).toContainEqual({ type: "claim", sentence: 0, ok: true });
    expect(ev).toContainEqual({ type: "claim", sentence: 1, ok: false, reason: 'Not in your CV or the ad: "Kubernetes"' });
    expect(ev[ev.length - 1]).toEqual({ type: "done" });
  });

  it("passes a served paragraph's restates-the-ad flag through, and drops a malformed one (owner 10:50)", async () => {
    const sse = [
      'event: chunk\ndata: {"text":"I built a Go service.\\n\\n","para":0}\n\n',
      'event: chunk\ndata: {"text":"Acme designs lending tools.","para":1}\n\n',
      'event: flag\ndata: {"para":1,"kind":"restates_ad","message":"This paragraph repeats the ad, rewrite it?"}\n\n',
      'event: flag\ndata: {"para":"x","kind":"restates_ad","message":"bad"}\n\n',
      "event: done\ndata: {}\n\n",
    ].join("");
    const ev = await all(coverEvents(sseFrames(body(sse))));
    expect(ev.filter((e) => e.type === "flag")).toEqual([{ type: "flag", para: 1, kind: "restates_ad", message: "This paragraph repeats the ad, rewrite it?" }]);
  });

  it("maps draws frames to note-wide sentence numbers (JR-68b)", async () => {
    const sse = [
      'event: chunk\ndata: {"text":"Dear team,\\n\\n","para":0}\n\n',
      'event: chunk\ndata: {"text":"I built a Go service. I ran tests. ","para":1}\n\n',
      'event: draws\ndata: {"para":1,"start":1,"sentences":[{"text":"I ran tests.","bullet_id":"b2","bullet":"Wrote pytest suites","score":0.81}]}\n\n',
      'event: draws\ndata: {"para":0,"start":0,"sentences":[{"text":"Dear team,","bullet_id":null,"bullet":null,"score":0.3}]}\n\n',
      "event: done\ndata: {}\n\n",
    ].join("");
    const ev = await all(coverEvents(sseFrames(body(sse))));
    expect(ev).toContainEqual({ type: "draws", sentence: 2, bullet: "Wrote pytest suites", score: 0.81 });
    expect(ev).toContainEqual({ type: "draws", sentence: 0, bullet: null, score: 0.3 });
  });

  it("an error frame throws, so the writer shows it", async () => {
    await expect(all(coverEvents(sseFrames(body('event: error\ndata: {"code":"budget_exhausted","message":"Daily cap reached"}\n\n'))))).rejects.toThrow("Daily cap reached");
  });

  it("reopens from the shown sentences: cancel first, and from = their text", async () => {
    let asked = ""; let sent: unknown = null;
    const open = async (path: string, _s: AbortSignal, json?: unknown) => { asked = path; sent = json; return body('event: done\ndata: {}\n\n'); };
    const ev: CoverEvent[] = await all(coverSource(open, "e1", DEFAULT_DIALS, "One. Two. Thr", 2, new AbortController().signal));
    expect(ev[0]).toEqual({ type: "cancel", from: 2 });
    // e2e-live #9: the letter text goes in the POST body, never the URL (request logs keep URLs).
    expect(asked).toBe("/cover/e1/stream");
    expect(sent).toEqual({ warmth: 0.5, technical: 0.5, length: 0.5, from: "One. Two. " });
  });
});

// Owner 03:50: a big gap between paragraphs. A paragraph's last chunk ending in blank lines plus the join's own two
// newlines gave three blank lines; the joined text keeps exactly one, also when resuming from shown text.
describe("one blank line between paragraphs", () => {
  const frames = async function* (chunks: [number, string][]) {
    for (const [para, text] of chunks) yield { event: "message", data: { type: "chunk", para, text } };
  };
  const joined = async (chunks: [number, string][], shown = "") =>
    shown + (await all(coverEvents(frames(chunks), shown))).map((e) => (e as { text?: string }).text ?? "").join("");
  it("a trailing blank line on the paragraph is not doubled", async () => {
    expect(await joined([[0, "First one."], [0, " Ends here.\n\n"], [1, "\n\nSecond."]])).toBe("First one. Ends here.\n\nSecond.");
  });
  it("no run of three newlines inside chunks either", async () => {
    expect(await joined([[0, "A.\n\n\n\nB."], [1, "C."]])).toBe("A.\n\nB.\n\nC.");
  });
  it("resuming after shown text that ends in a blank line", async () => {
    expect(await joined([[1, "\nNext."]], "First.\n\n")).toBe("First.\n\nNext.");
  });
});
