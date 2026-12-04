// Cover v4 A (.tsf/briefs/cover-v4.md): the three bugs the owner saw on the live writer, each as a test.
import { render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { ApiRequestError } from "../lib/api";
import { claimReason } from "../lib/cover";
import { coverEvents, type CoverFrame } from "../lib/coverstream";
import type { CoverAxes, CoverEvent, Dials } from "../lib/cover";

const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const READ: CoverAxes = { axes: [], gaps: [], dead_band: 0.05 };

/** The writer's whole text each time it measures its axes (on every finished pass). */
function axesSpy() {
  const seen: string[] = [];
  const axes = vi.fn(async (t: string) => { seen.push(t); return READ; });
  return { seen, axes };
}

describe("cover v4 A1: a rewrite never splices onto a partial sentence", () => {
  it("a pass that restarts the letter after a stall leaves one opening, not two", async () => {
    const OPEN = "Fernhill Labs builds tools for clinics. I am writing about the Junior Platform Engineer role.";
    const asks: string[] = [];
    const write = async function* (_d: Dials, prefix: string): AsyncGenerator<CoverEvent> {
      asks.push(prefix);
      if (asks.length === 1) {
        yield { type: "token", text: "Fernhill Labs builds tools for clinics. I am writing about the Junior Platform" };
        throw new ApiRequestError(502, "invalid", "model unavailable");
      }
      // The model starts over instead of continuing from the prefix.
      yield { type: "token", text: "Fernhill Labs builds tools for clinics. I am writing " };
      yield { type: "token", text: "about the Junior Platform Engineer role." };
      yield { type: "done" };
    };
    const { seen, axes } = axesSpy();
    render(<SpaceshipWriter write={write} base={BASE} axes={axes} />);
    await waitFor(() => expect(seen.at(-1)).toBe(OPEN), { timeout: 5000, onTimeout: (e) => { e.message += `\nseen: ${JSON.stringify(seen)}\nasks: ${JSON.stringify(asks)}`; return e; } });
    expect(asks).toHaveLength(2);
  }, 10000);
});

describe("cover v4 A2: a sentence that was not checked is neutral", () => {
  const LETTER = "I ship Go services at Kestrel. I have ten years of Rust. I enjoy clear docs.";
  const CHECKS = [
    { supported: false, unsupported: ["not checked"] },
    { supported: false, unsupported: ["ten years of Rust"] },
    { supported: false, unsupported: ["not checked: budget"] },
  ];

  it("counts and lists only the real unsupported claim, naming its words", async () => {
    render(<SpaceshipWriter write={async function* () { /* saved letter */ }} base={BASE} initial={LETTER} initialChecks={CHECKS} />);
    const checks = await screen.findByRole("region", { name: "Checks" });
    expect(within(checks).getByText("1 claim to check")).toBeInTheDocument();
    expect(within(checks).getByText(/ten years of Rust/)).toBeInTheDocument();
    // Lead: a check that never ran stays visibly distinct, never a failed claim.
    expect(within(checks).getByText(/2 sentences not checked yet/)).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/shows not checked|"not checked/i);
    expect(document.body.textContent).not.toMatch(/Sentence \d/);
  });

  it("all backed reads as one line", async () => {
    render(<SpaceshipWriter write={async function* () { /* saved letter */ }} base={BASE} initial={LETTER}
      initialChecks={[{ supported: true, unsupported: [] }, { supported: true, unsupported: [] }, { supported: true, unsupported: [] }]} />);
    const checks = await screen.findByRole("region", { name: "Checks" });
    expect(within(checks).getByText("All claims backed by your CV")).toBeInTheDocument();
  });

  it("claimReason gives no reason for a check that never ran", () => {
    expect(claimReason(["not checked"])).toBeNull();
    expect(claimReason(["not checked: budget", "not checked"])).toBeNull();
    expect(claimReason(["ten years of Rust"])).toMatch(/ten years of Rust/);
    expect(claimReason(["not checked", "ten years of Rust"])).not.toMatch(/not checked/);
  });

  it("a stream check that mixes a skip with a real miss names only the miss", async () => {
    async function* frames(): AsyncGenerator<CoverFrame> {
      yield { event: "chunk", data: { text: "I ship Go. I know Rust.", para: 0 } };
      yield { event: "check", data: { para: 0, sentences: [{ supported: false, unsupported: ["not checked"] }, { supported: false, unsupported: ["not checked", "Rust"] }] } };
    }
    const out: CoverEvent[] = [];
    for await (const e of coverEvents(frames())) out.push(e);
    const claims = out.filter((e) => e.type === "claim");
    expect(claims).toHaveLength(1);
    expect(JSON.stringify(claims)).not.toMatch(/not checked/);
  });
});

describe("cover v4 A4: a stream that ends mid-letter never leaves half a sentence", () => {
  it("rolls back to the last full sentence and says so", async () => {
    const write = async function* (): AsyncGenerator<CoverEvent> {
      yield { type: "token", text: "Fernhill Labs builds tools for clinics. Its primary" };
      yield { type: "done" };
    };
    const { seen, axes } = axesSpy();
    render(<SpaceshipWriter write={write} base={BASE} axes={axes} />);
    await waitFor(() => expect(seen.at(-1)).toBe("Fernhill Labs builds tools for clinics."), { timeout: 4000 });
    expect(await screen.findByText(/stopped mid-sentence/i)).toBeInTheDocument();
  });

  it("a stall (no words for a while) is ended the same way", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const write = async function* (_d: Dials, _p: string, signal: AbortSignal): AsyncGenerator<CoverEvent> {
        yield { type: "token", text: "Fernhill Labs builds tools for clinics. Its primary" };
        await new Promise((r) => signal.addEventListener("abort", r));
      };
      const { seen, axes } = axesSpy();
      render(<SpaceshipWriter write={write} base={BASE} axes={axes} />);
      await vi.advanceTimersByTimeAsync(30000);
      await vi.advanceTimersByTimeAsync(4000); // the axes reading after the roll-back waits out its 3 s floor
      await waitFor(() => expect(seen.at(-1)).toBe("Fernhill Labs builds tools for clinics."));
      expect(screen.getByText(/stopped mid-sentence/i)).toBeInTheDocument();
    } finally { vi.useRealTimers(); }
  });
});

describe("cover v4 E3: plain messaging when the fast share or call budget is spent", () => {
  it("never says Daily limit reached while letters remain", async () => {
    const { capLine, PAUSED } = await import("../components/cover/SpaceshipWriter");
    expect(capLine("the daily cover note budget is spent", { left: 12, limit: 15 })).toBe(PAUSED);
    expect(capLine("today's fast budget is spent", { left: 3, limit: 15 })).toBe(PAUSED);
    expect(capLine("all 15 of today's letters are used", { left: 0, limit: 15 })).toBe("Today's letters are used");
    expect(PAUSED).toBe("Live rewrites paused until 00:00 · drafts still work");
  });

  it("a spent share hides the Endings chip instead of explaining it", async () => {
    const LETTER = "I ship Go services at Kestrel. I enjoy clear docs.";
    const variants = vi.fn(async () => ({ variants: [], reason: "cap" }));
    render(<SpaceshipWriter write={async function* () { /* saved */ }} base={BASE} initial={LETTER} variants={variants} />);
    const chip = document.querySelector<HTMLButtonElement>('[data-chip="endings"]')!;
    await waitFor(() => expect(chip.hidden).toBe(false));
    chip.click();
    await waitFor(() => expect(variants).toHaveBeenCalled());
    await waitFor(() => expect(chip.hidden).toBe(true));
    expect(await screen.findByText("Live rewrites paused until 00:00 · drafts still work")).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/fast budget/);
  });
});
