import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { server } from "./server";
import { API, delivery } from "./fixtures";
import { Lab } from "../components/Lab";
import { Inspector } from "../components/Inspector";
import { SessionProvider } from "../lib/session";
import { devAuth, type AuthAdapter } from "../lib/auth";
import type { LiveSource } from "../lib/feed";
import { buildTimeline } from "../lib/timeline";
import { toRunConfig, defaultForm } from "../lib/labform";
import type { Run } from "../lib/types";

vi.mock("../components/Chart", () => ({
  Chart: ({ title, x }: { title: string; x: number[] }) => <div data-testid="chart">{title}:{x.length}</div>,
}));

const finished: Run = {
  id: "r1", status: "done", started_at: "2026-12-02T10:00:00Z",
  config: { mode: "sharded", rate_per_s: 5, count: 50 },
  results: { events: 50, p50_ms: 20, p95_ms: 80, p99_ms: 120, msgs_per_event: 12, recall_vs_exact: 1, throughput_per_s: 4.9, degraded_events: 0 },
};
const live: LiveSource = { deliveries: () => () => {}, runs: (cb) => { cb([finished]); return () => {}; } };

const publicAuth: AuthAdapter = { ...devAuth, onChange: (cb) => { cb(null); return () => {}; } };

describe("Lab", () => {
  it("POSTs the form as a run config, including faults", async () => {
    let body: unknown;
    server.use(http.post(`${API}/lab/runs`, async ({ request }) => {
      body = await request.json();
      return HttpResponse.json({ id: "abcdef123456", status: "pending", config: body });
    }));
    render(<SessionProvider auth={devAuth} live={live}><Lab /></SessionProvider>);
    const u = userEvent.setup();
    await waitFor(() => expect(screen.getByRole("button", { name: "Start run" })).toBeEnabled());
    await u.selectOptions(screen.getByLabelText("matcher-1 fault"), "delay");
    await u.click(screen.getByRole("button", { name: "Start run" }));
    await waitFor(() => expect(body).toBeDefined());
    expect(body).toEqual({ mode: "sharded", rate_per_s: 5, count: 50, faults: { "matcher-1": { kind: "delay", delay_ms: 100 } } });
    expect(await screen.findByRole("status", { name: "Run message" })).toHaveTextContent("Run abcdef12 pending");
  });

  it("charts recorded runs and disables starting for public visitors", async () => {
    render(<SessionProvider auth={publicAuth} live={live}><Lab /></SessionProvider>);
    // Public visitors open on the recorded runs; the form is one tab over, visible but disabled.
    await userEvent.setup().click(await screen.findByRole("tab", { name: "New run" }));
    expect(await screen.findByRole("note")).toHaveTextContent("allowlisted account");
    expect(screen.getByRole("button", { name: "Start run" })).toBeDisabled();
    expect(screen.getAllByTestId("chart")[0]).toHaveTextContent("Latency per run:1");
    expect(screen.getByText("80 ms")).toBeInTheDocument();
  });

  it("only sends k for nearest-k and bounded", () => {
    const f = defaultForm();
    expect(toRunConfig(f)).not.toHaveProperty("k");
    expect(toRunConfig({ ...f, mode: "nearest-k", k: 3 })).toMatchObject({ k: 3 });
  });
});

describe("Inspector timeline", () => {
  it("uses recorded hops and call latencies, nothing else", () => {
    const { segments, totalMs } = buildTimeline(delivery);
    expect(segments.map((s) => [s.id, s.startMs, s.durMs])).toEqual([
      ["embed", 0, 80], ["route", 80, 3500], ["call-0", 3580, 4.2], ["call-1", 3580, 61], ["deliver", 3640, 60],
    ]);
    expect(totalMs).toBe(3700);
    expect(segments.find((s) => s.id === "route")?.possibleColdStart).toBe(true);
    expect(segments.find((s) => s.id === "call-1")?.startAssumed).toBe(true);
  });

  it("renders a trace table with the cold-start label", () => {
    render(<Inspector deliveries={[delivery]} />);
    expect(screen.getByRole("table", { name: "Trace" })).toHaveTextContent("possible cold start");
    expect(screen.getByRole("img")).toHaveAccessibleName(/matcher-0, matcher-1/);
  });
});

describe("Lab finding", () => {
  it("states what the fastest run bought and cost against sharded", async () => {
    const { finding } = await import("../components/Lab");
    const mk = (mode: Run["config"]["mode"], p95: number, recall: number, k?: number): Run => ({
      id: mode, status: "done", config: { mode, rate_per_s: 5, count: 50, ...(k ? { k } : {}) },
      results: { events: 50, p50_ms: 1, p95_ms: p95, p99_ms: 1, msgs_per_event: 1, recall_vs_exact: recall, throughput_per_s: 1, degraded_events: 0 },
    });
    expect(finding([mk("sharded", 62, 1), mk("nearest-k", 38, 0.71, 2)])).toBe(
      "Sharded keeps recall at 1.000; nearest-k k=2 is 39% faster at p95 and misses 29% of matches.");
  });
});
