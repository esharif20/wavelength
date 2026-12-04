// The Go api marshals a nil slice (and an unset pointer) as JSON null, not [] or {}. This runs every Job Radar page
// against the sample store with its answers rewritten that way, over HTTP, so the client's normalisers run as live.
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { server } from "./server";
import { API } from "./fixtures";
import { App } from "../App";
import { SessionProvider } from "../lib/session";
import { devAuth } from "../lib/auth";
import type { LiveSource } from "../lib/feed";
import { createSampleStore } from "../lib/jobstore";
import type { JobsApi } from "../lib/jobsapi";
import { jobHandlers } from "../mock/jobs";
import { SAMPLE_TAILORINGS } from "../lib/jobsample";
import { openMore } from "./more";
import { ErrorBoundary } from "../components/shell/ErrorBoundary";

/** empty: [] -> null. leaves: also every array inside a record of a list, and every list of plain values.
 *  objects: also each object that can be absent, set to null (or added as null where the sample leaves it out).
 *  all: every nested array and every such object. */
type Mode = "empty" | "leaves" | "objects" | "all";
const ABSENT = new Set(["route", "hops", "dots", "fill_stats", "older", "from_linkedin", "application", "delivery", "contributions"]);
/** Keys the sample store leaves out but the api may send as null, by method. */
const ADDED: Record<string, string[]> = {
  inbox: ["older", "from_linkedin", "spoke_ids", "dots"], search: ["older", "spoke_ids", "dots"],
  getProfile: ["fill_stats", "own_spokes", "rules"], uploadCv: ["fill_stats", "own_spokes", "rules"],
};

function goNil(v: unknown, mode: Mode, depth = 0, inList = false): unknown {
  const objects = mode === "objects" || mode === "all";
  if (Array.isArray(v)) {
    if (v.length === 0) return null;
    if (depth > 0 && mode === "all") return null;
    const records = v.every((x) => x !== null && typeof x === "object");
    if (depth > 0 && mode === "leaves" && (inList || !records)) return null;
    return v.map((x) => goNil(x, mode, depth + 1, true));
  }
  if (v !== null && typeof v === "object") {
    return Object.fromEntries(Object.entries(v).map(([k, x]) =>
      [k, objects && ABSENT.has(k) && x !== null && typeof x === "object" ? null : goNil(x, mode, depth + 1, inList)]));
  }
  return v;
}

/** Every answer of the store, rewritten the Go way; `keep` gives some methods a milder mode so a page stays reachable.
 *  The cover note is a stream of text events, fuzzed by its own handler below. */
function goStore(s: JobsApi, mode: Mode, keep: Partial<Record<keyof JobsApi, Mode>> = {}): JobsApi {
  return new Proxy(s, {
    get(t, k) {
      const f = Reflect.get(t, k);
      if (typeof f !== "function" || k === "cover") return f;
      const m = keep[k as keyof JobsApi] ?? mode;
      return (...a: unknown[]) => {
        const r = (f as (...a: unknown[]) => unknown).apply(t, a);
        if (!(r instanceof Promise)) return r;
        return r.then((x) => {
          const y = goNil(x, m);
          const add = (m === "objects" || m === "all") ? ADDED[k as string] : undefined;
          return add && y && typeof y === "object" && !Array.isArray(y) ? { ...Object.fromEntries(add.map((key) => [key, null])), ...Object.fromEntries(Object.entries(y).filter(([key]) => !add.includes(key))) } : y;
        });
      };
    },
  });
}

const live: LiveSource = { deliveries: () => () => {}, runs: () => () => {} };
const CRASH = /Cannot read|Cannot convert|not iterable|is not a function|is not an object|render failed|failed to draw/;
let errors: string[];
let log: string[];

beforeEach(() => {
  errors = [];
  vi.spyOn(console, "error").mockImplementation((...a: unknown[]) => {
    const s = a.map((x) => (x instanceof Error ? `${x.name}: ${x.message} ${(x.stack ?? "").split("\n")[1]?.trim()}` : String(x))).join(" ");
    if (a.some((x) => x instanceof Error) || CRASH.test(s)) errors.push(s);
  });
});
afterEach(() => vi.restoreAllMocks());

/** The cover stream as Go writes it: a supported sentence's `unsupported` is a nil slice, and a check may have no sentences. */
const coverStream = http.post(`${API}/cover/:id/stream`, () => {
  const enc = new TextEncoder();
  const frame = (event: string, data: unknown) => enc.encode(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`);
  return new HttpResponse(new ReadableStream<Uint8Array>({
    start(c) {
      c.enqueue(frame("chunk", { text: "I build data platforms. ", para: 0 }));
      c.enqueue(frame("check", { para: 0, sentences: [{ text: "I build data platforms. ", supported: true, unsupported: null }] }));
      c.enqueue(frame("check", { para: 0, sentences: null }));
      c.enqueue(frame("done", {}));
      c.close();
    },
  }), { headers: { "Content-Type": "text/event-stream" } });
});

/** The owner at a hash route, under the production error boundary, with the store's answers rewritten the Go way. */
async function at(hash: string, mode: Mode, opts: { prep?: (s: JobsApi) => void; keep?: Partial<Record<keyof JobsApi, Mode>> } = {}) {
  const s = createSampleStore();
  opts.prep?.(s);
  const store = goStore(s, mode, opts.keep);
  log = [];
  server.use(coverStream, ...jobHandlers(API, () => store, (m, path) => log.push(`${m} ${path}`)));
  location.hash = hash;
  render(<SessionProvider auth={devAuth} live={live}><ErrorBoundary><App /></ErrorBoundary></SessionProvider>);
}
const settle = () => new Promise((r) => setTimeout(r, 300));
const heading = (name: string | RegExp) => screen.findByRole("heading", { name });
/** Waits until each request was made (a prefix of "METHOD /path"). */
const asked = (...want: string[]) => waitFor(() => { for (const w of want) expect(log.some((l) => l.startsWith(w))).toBe(true); });
/** Nothing on the page reads like a crash, and nothing was logged as one. */
async function clean() {
  await settle();
  expect(errors.join("\n")).toBe("");
  expect(screen.queryByText(/failed to draw/)).toBeNull();
  expect(document.body.textContent ?? "").not.toMatch(/Cannot read|Cannot convert|not iterable|is not a function|is not an object|NaN|undefined/);
}
const click = async (el: HTMLElement | null) => { if (el && !el.hasAttribute("disabled")) await userEvent.setup().click(el); };

const firstTop = async () => (await createSampleStore().inbox()).top.find((x) => x.kind !== "hiring_soon")!.event_id;
const readyTailoring = Object.entries(SAMPLE_TAILORINGS).find(([, x]) => x.status === "ready")![0];

describe.each<Mode>(["empty", "leaves", "objects", "all"])("Go nil from the api (%s)", (mode) => {
  // With every list null the inbox is empty and nothing can be selected: the item fields are fuzzed as leaves and objects.
  const selectable = mode === "all" ? "objects" : mode;

  it("Jobs with a job selected, its Why panel, trip dock and stage tabs", async () => {
    await at(`#/jobs/${await firstTop()}`, mode, { keep: { inbox: selectable } });
    await heading("Today");
    await heading("Job overview");
    await heading("Live");
    await asked("GET /inbox", "GET /activity", "GET /market", "GET /profile");
    await waitFor(() => expect(screen.getByTestId("match-label")).toBeInTheDocument());
    await click(screen.getByRole("button", { name: /^The maths/ }));
    expect(screen.getByRole("list", { name: "Score parts" })).toBeInTheDocument();
    for (const name of [/Below the line/, /Older, still open/, /^\+\d+ more/]) await click(screen.queryByRole("button", { name }));
    await click(screen.queryByRole("radio", { name: "Pipeline" }));
    const stage = screen.getByRole("region", { name: "Job stage" });
    for (const name of ["Why it fits", "Steer"]) { await click(within(stage).getByRole("tab", { name })); await settle(); }
    await click(await within(stage).findByRole("button", { name: "Tailor CV" })); await settle();
    await clean();
  }, 20000);

  it("Jobs with no job to select (an empty inbox)", async () => {
    await at("#/jobs", mode, { prep: (s) => { s.inbox = async () => ({ top: [], below: { count: 0, items: [] }, older: { count: 0, items: [] } }); } });
    await heading("Today");
    await heading("Job overview");
    await asked("GET /inbox", "GET /activity");
    expect(await screen.findByText("Pick a job to see why it scored what it did.")).toBeInTheDocument();
    await click(screen.queryByRole("radio", { name: "Pipeline" }));
    await clean();
  }, 20000);

  it("Tailor", async () => {
    // The tabs open only for a kept job, so the inbox keeps its application states; the tailoring takes the full mode.
    await at(`#/tailor/${readyTailoring}`, mode, { keep: { inbox: mode === "leaves" ? "leaves" : "empty" } });
    await heading("Today");
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await waitFor(() => expect(within(stage).getByRole("button", { name: "Tailor CV" })).toHaveAttribute("aria-pressed", "true"));
    await asked(`GET /tailorings/${readyTailoring}`);
    await settle();
    await click(within(stage).queryAllByRole("button", { name: /^Bullet \d+$/ })[0] ?? null);
    await click(within(stage).queryByRole("button", { name: "Show .tex" }));
    await clean();
  }, 20000);

  it("Cover note tab", async () => {
    await at("#/jobs", mode, { keep: { inbox: mode === "leaves" ? "leaves" : "empty" } });
    await heading("Today");
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await waitFor(() => expect(within(stage).getByRole("button", { name: "Write note" })).toBeEnabled());
    await click(await within(stage).findByRole("button", { name: "Write note" }));
    await heading("Cover note");
    // Cover v2: the letter shows up to the knob; End on the knob shows all of it.
    await waitFor(() => expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/)).toBeInTheDocument(), { timeout: 8000 });
    within(stage).getByRole("button", { name: /^Drag to read the letter/ }).focus();
    await userEvent.setup().keyboard("{End}");
    await waitFor(() => expect(within(stage).getByTestId("cover-text")).toHaveTextContent("I build data platforms."));
    await clean();
  }, 20000);

  it("Search, its tabs and the Market dock", async () => {
    await at("#/search", mode);
    await heading("Search jobs");
    await heading("Market");
    await heading("Sweep");
    await asked("POST /search", "GET /market/families", "GET /activity");
    await settle();
    // The Market opens on Families; its skill table loads with the Skills tab.
    await click(screen.getByRole("tab", { name: "Skills" }));
    await asked("GET /market?", "GET /market/next");
    await settle();
    for (const name of ["Dials", "More"]) { await click(screen.getByRole("tab", { name })); await settle(); }
    await asked("GET /baselines");
    await userEvent.setup().type(screen.getByLabelText("Skills to add"), "Rust{Enter}");
    await asked("POST /whatif");
    await click(screen.getByRole("tab", { name: "Results" }));
    await click(screen.queryByRole("radio", { name: "Everything" }));
    await click(screen.queryByRole("radio", { name: "Newest" }));
    await click(screen.queryByRole("button", { name: /Older, still open/ }));
    await click(screen.queryAllByRole("button", { name: /^Show the \d+ jobs asking for/ })[0] ?? null);
    await click(screen.queryByRole("radio", { name: "Kept" }));
    await clean();
  }, 20000);

  it("Queue", async () => {
    await at("#/queue", mode);
    await heading("Apply queue");
    await asked("GET /applications");
    await clean();
  }, 20000);

  it("Queue with no applications", async () => {
    await at("#/queue", mode, { prep: (s) => { s.applications = async () => []; } });
    await heading("Apply queue");
    await asked("GET /applications");
    await clean();
  }, 20000);

  it("Profile, with the Loops panel and the folded setup", async () => {
    await at("#/profile", mode);
    await heading("Your CV");
    await heading("Aim");
    await click(await screen.findByRole("button", { name: /How it's going/ }));
    await heading("How Wavelength is doing for you");
    await asked("GET /profile", "GET /loops");
    await openMore();
    await asked("GET /taste");
    await clean();
  }, 20000);
});
