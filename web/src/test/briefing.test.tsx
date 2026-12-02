import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Briefing } from "../components/Briefing";
import { SessionProvider } from "../lib/session";
import { devAuth } from "../lib/auth";
import { briefingReducer, initialBriefing, segments, type BriefingSocket, type ServerFrame } from "../lib/briefing";
import { sub } from "./fixtures";
import type { LiveSource } from "../lib/feed";

class FakeSocket implements BriefingSocket {
  sent: Record<string, unknown>[] = [];
  readyState = 1;
  onopen: BriefingSocket["onopen"] = null;
  onmessage: BriefingSocket["onmessage"] = null;
  onclose: BriefingSocket["onclose"] = null;
  onerror: BriefingSocket["onerror"] = null;
  send(d: string) { this.sent.push(JSON.parse(d)); }
  close() { this.readyState = 3; }
  open() { this.onopen?.({}); }
  push(f: ServerFrame) { act(() => this.onmessage?.({ data: JSON.stringify(f) })); }
}

const live: LiveSource = { deliveries: () => () => {}, runs: () => () => {} };

function setup() {
  const sock = new FakeSocket();
  render(<SessionProvider auth={devAuth} live={live}><Briefing sub={sub} factory={() => sock} /></SessionProvider>);
  return sock;
}

describe("briefing reducer", () => {
  it("places the marker at weights_applied.at_token and pairs it with the weights that were sent", () => {
    let s = briefingReducer(initialBriefing, { type: "connect" });
    for (const [i, t] of ["A", "B", "C", "D"].entries()) s = briefingReducer(s, { type: "frame", frame: { type: "token", text: t, i } });
    s = briefingReducer(s, { type: "sent_weights", weights: { security: 0.3 } });
    s = briefingReducer(s, { type: "frame", frame: { type: "weights_applied", at_token: 3 } });
    s = briefingReducer(s, { type: "frame", frame: { type: "token", text: "E", i: 4 } });
    expect(s.markers).toEqual([{ atToken: 3, weights: { security: 0.3 } }]);
    expect(segments(s.tokens, s.markers).map((x) => [x.text, x.marker?.atToken])).toEqual([["ABC", undefined], ["DE", 3]]);
  });
});

describe("Briefing panel", () => {
  it("sends start, streams tokens, sends coalesced weights mid-stream and marks the change", async () => {
    const sock = setup();
    const u = userEvent.setup();
    await u.click(screen.getByRole("button", { name: "Write a briefing" }));
    sock.open();
    expect(sock.sent[0]).toEqual({ type: "start", sub_id: "sub1", weights: {}, max_tokens: 300 });

    sock.push({ type: "token", text: "Hello ", i: 0 });
    sock.push({ type: "token", text: "world", i: 1 });
    expect(screen.getByLabelText("Briefing text")).toHaveTextContent("Hello world");

    const slider = await screen.findByRole("slider", { name: "Security" });
    slider.focus();
    await u.keyboard("{ArrowRight}{ArrowRight}");
    await waitFor(() => expect(sock.sent.filter((m) => m.type === "weights")).toHaveLength(1));
    expect(sock.sent[1]).toEqual({ type: "weights", weights: { security: 0.1 } });

    sock.push({ type: "weights_applied", at_token: 2 });
    sock.push({ type: "token", text: " again", i: 2 });
    expect(screen.getByText("weights changed at token 2")).toBeInTheDocument();
    sock.push({ type: "done", tokens: 3, tok_per_s: 31.4 });
    expect(screen.getByRole("status", { name: "Briefing status" })).toHaveTextContent("31.4 tok/s");
  });

  it("shows the budget and, when spent, the cached briefing", async () => {
    const sock = setup();
    await userEvent.setup().click(screen.getByRole("button", { name: "Write a briefing" }));
    sock.open();
    sock.push({ type: "budget", remaining_s: 420 });
    expect(screen.getByRole("status", { name: "Briefing status" })).toHaveTextContent("7 GPU min left today");
    sock.push({ type: "error", code: "budget_exhausted", message: "Daily GPU limit reached.", text: "Yesterday's briefing text." });
    expect(screen.getByRole("alert")).toHaveTextContent("Today's GPU budget is spent.");
    expect(screen.getByText("Yesterday's briefing text.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Write again" })).toBeDisabled();
  });

  it("shows other errors as they are", async () => {
    const sock = setup();
    await userEvent.setup().click(screen.getByRole("button", { name: "Write a briefing" }));
    sock.open();
    sock.push({ type: "error", code: "not_found", message: "Subscription not found." });
    expect(screen.getByRole("alert")).toHaveTextContent("Subscription not found.");
  });
});
