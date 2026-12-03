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
    expect(ev).toContainEqual({ type: "claim", sentence: 1, ok: false, reason: "Not in your CV or the job ad: Kubernetes" });
    expect(ev[ev.length - 1]).toEqual({ type: "done" });
  });

  it("an error frame throws, so the writer shows it", async () => {
    await expect(all(coverEvents(sseFrames(body('event: error\ndata: {"code":"budget_exhausted","message":"Daily cap reached"}\n\n'))))).rejects.toThrow("Daily cap reached");
  });

  it("reopens from the shown sentences: cancel first, and from = their text", async () => {
    let asked = "";
    const open = async (path: string) => { asked = path; return body('event: done\ndata: {}\n\n'); };
    const ev: CoverEvent[] = await all(coverSource(open, "e1", DEFAULT_DIALS, "One. Two. Thr", 2, new AbortController().signal));
    expect(ev[0]).toEqual({ type: "cancel", from: 2 });
    const q = new URL(asked, "http://x").searchParams;
    expect(q.get("from")).toBe("One. Two. ");
    expect(q.get("warmth")).toBe("0.50");
  });
});
