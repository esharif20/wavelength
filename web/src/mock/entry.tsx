import { fakePush, setPushPlatform } from "../lib/push";
import { createRoot } from "react-dom/client";
import { http, HttpResponse } from "msw";
import { setupWorker } from "msw/browser";
import "../index.css";
import { App } from "../App";
import { SessionProvider } from "../lib/session";
import { devAuth, type AuthAdapter } from "../lib/auth";
import type { LiveSource } from "../lib/feed";
import { concepts, deliveries, runs, subscription } from "./data";
import { jobHandlers } from "./jobs";
import { createSampleStore } from "../lib/jobstore";
import { heavyFamilies, heavyJobs, heavyProfile } from "./heavy";

const heavy = new URLSearchParams(location.search).has("heavy");
if (heavy) heavyJobs();
// One store for the page, so keep/skip and moves persist until reload.
const jobStore = createSampleStore();
if (heavy) { await heavyProfile(jobStore); heavyFamilies(jobStore); }

const q = new URLSearchParams(location.search);
const as = q.get("as") ?? "owner"; // owner | public
const API = "http://localhost:8000";

const live: LiveSource = {
  deliveries: (_w, cb) => { setTimeout(() => cb(deliveries), 50); return () => {}; },
  runs: (cb) => { setTimeout(() => cb(runs), 50); return () => {}; },
};
const publicAuth: AuthAdapter = { ...devAuth, onChange: (cb) => { cb(null); return () => {}; } };

// Scripted Briefing stream: tokens, one weights change, done.
class MockSocket {
  readyState = 1; onopen: any; onmessage: any; onclose: any; onerror: any;
  timer: any; i = 0; sent = 0;
  constructor() { setTimeout(() => this.onopen?.({}), 20); }
  send(d: string) {
    const m = JSON.parse(d);
    if (m.type === "start") this.run();
    if (m.type === "weights") setTimeout(() => this.emit({ type: "weights_applied", at_token: this.i + 1 }), 100);
    if (m.type === "stop") clearInterval(this.timer);
  }
  emit(f: unknown) { this.onmessage?.({ data: JSON.stringify(f) }); }
  run() {
    const words = "Three releases this week matter for small-model inference. llama.cpp shipped faster Q4 kernels on Apple silicon, and a new paper reports a 2.1x speedup from speculative decoding on a laptop GPU. The KV-cache allocator on Show HN is 200 lines and worth reading before you reach for a larger framework.".split(" ");
    this.emit({ type: "budget", remaining_s: 540 });
    this.timer = setInterval(() => {
      if (this.i >= words.length) { clearInterval(this.timer); this.emit({ type: "done", tokens: this.i, tok_per_s: 28.4 }); return; }
      this.emit({ type: "token", text: words[this.i] + " ", i: this.i++ });
    }, 60);
  }
  close() { clearInterval(this.timer); }
}

const worker = setupWorker(
  http.post(`${API}/wake`, () => new HttpResponse(null, { status: 204 })),
  http.get(`${API}/concepts`, () => HttpResponse.json(concepts)),
  http.get(`${API}/subscriptions`, () => as === "owner" ? HttpResponse.json([subscription]) : HttpResponse.json({ code: "forbidden", message: "no" }, { status: 403 })),
  http.patch(`${API}/subscriptions/:id`, async ({ request }) => HttpResponse.json({ subscription: { ...subscription, ...(await request.json() as object) }, index_version: 13 })),
  http.post(`${API}/subscriptions/:id/replay`, () => HttpResponse.json({ matches: deliveries.slice(0, 5).map((d) => ({ event: d.event, score: d.score, contributions: d.contributions })) })),
  http.post(`${API}/sandbox`, () => HttpResponse.json({ subscription: { ...subscription, owner_uid: "sandbox", weights: {} }, token: "sbx" })),
  ...jobHandlers(API, () => jobStore),
  http.post(`${API}/lab/runs`, () => HttpResponse.json({ id: "run9", status: "pending", config: { mode: "sharded", rate_per_s: 5, count: 50 } })),
);

// msw's worker owns "/" here, so push is a stand-in: permission on click, a fixed token, no real worker.
setPushPlatform(fakePush());

worker.start({ onUnhandledFrame: "bypass", quiet: true }).then(() => {
  // After start: msw wraps WebSocket while starting.
  (window as unknown as { WebSocket: unknown }).WebSocket = MockSocket;
  createRoot(document.getElementById("root")!).render(
    <SessionProvider auth={as === "owner" ? devAuth : publicAuth} live={live}><App /></SessionProvider>,
  );
});
