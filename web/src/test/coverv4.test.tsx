// Cover v4 A (.tsf/briefs/cover-v4.md): the three bugs the owner saw on the live writer, each as a test.
import { render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { steerByAdPhrase } from "./knobgesture";

/** Cover feel 3: the sentence tools are in the toolbar (no keys on the knob) and act on the sentence at the knob. */
const tool = (u: { click(e: Element): Promise<void> }, name: string) =>
  u.click(within(screen.getByRole("toolbar", { name: "Sentence tools" })).getByRole("button", { name }));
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
  it("rolls back to the last full sentence, quietly (owner 10:50)", async () => {
    const write = async function* (): AsyncGenerator<CoverEvent> {
      yield { type: "token", text: "Fernhill Labs builds tools for clinics. Its primary" };
      yield { type: "done" };
    };
    const { seen, axes } = axesSpy();
    render(<SpaceshipWriter write={write} base={BASE} axes={axes} />);
    await waitFor(() => expect(seen.at(-1)).toBe("Fernhill Labs builds tools for clinics."), { timeout: 4000 });
    expect(screen.queryByText(/stopped mid-sentence/i)).toBeNull();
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
      expect(screen.queryByText(/stopped mid-sentence/i)).toBeNull();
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

describe("the bar #1: Lock", () => {
  it("a locked sentence survives 5 steers word for word, and every pass keeps it", async () => {
    const LOCKED = "At Kestrel I moved billing to queues.";
    const LETTER = `I ship Go services. ${LOCKED} I enjoy clear docs.`;
    const prefixes: string[] = [];
    let n = 0;
    const write = async function* (_d: Dials, prefix: string): AsyncGenerator<CoverEvent> {
      prefixes.push(prefix);
      yield { type: "token", text: ` Take ${++n}: I would like to talk.` };
      yield { type: "done" };
    };
    const { seen, axes } = axesSpy();
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} axes={axes} filename="lock-test" />);
    const knob = await screen.findByRole("button", { name: /^Drag to read the letter/ });
    knob.focus();
    // Back to inside the second sentence, then the toolbar's Lock locks it.
    const u = (await import("@testing-library/user-event")).default.setup();
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    await tool(u, "Lock");
    const pick = await screen.findByRole("region", { name: "Selected sentence" });
    expect(within(pick).getByText(LOCKED)).toBeInTheDocument();
    expect(within(pick).getByRole("button", { name: "Unlock" })).toHaveAttribute("aria-pressed", "true");
    // Further back, into the first sentence: a steer from here would reach the lock.
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    for (let i = 1; i <= 5; i++) {
      knob.focus();
      // A stored letter is the owner's: a steer (a phrase from the ad) writes on from the knob.
      await steerByAdPhrase(`steer ${i}`);
      await waitFor(() => expect(prefixes).toHaveLength(i));
      await waitFor(() => expect(seen.at(-1)).toContain(`Take ${i}`), { timeout: 6000 });
      // To the end (18 words), then back into the first sentence again.
      knob.focus();
      await u.keyboard("{End}" + "{ArrowLeft}".repeat(15));
    }
    expect(prefixes.every((p) => p.includes(LOCKED))).toBe(true);
    expect(seen.at(-1)).toContain(`I ship Go services. ${LOCKED}`);
    expect(JSON.parse(localStorage.getItem("wl.cover.locks.lock-test")!)).toEqual([LOCKED]);
  }, 40000);
});

describe("the bar #1: a lean keeps locked sentences byte-identical", () => {
  it("puts each locked sentence back at its place and rewrites the rest", async () => {
    const { keepLocked } = await import("../components/cover/SpaceshipWriter");
    const old = "I ship Go services. At Kestrel I moved billing to queues. I like docs.";
    const locked = new Set(["At Kestrel I moved billing to queues."]);
    const out = keepLocked(old, "I build Go services daily. At Kestrel, I led billing work. I write clear docs.", locked);
    expect(out).toContain("At Kestrel I moved billing to queues.");
    expect(out.indexOf("At Kestrel I moved")).toBeGreaterThan(out.indexOf("I build Go"));
    expect(out).toBe("I build Go services daily. At Kestrel I moved billing to queues. I write clear docs.");
    expect(keepLocked(old, "A. B.", new Set())).toBe("A. B.");
  });
});

describe("the bar #2: Aim", () => {
  it("a span edit changes only that span: every other byte is the same", async () => {
    const LETTER = "I ship Go services. At Kestrel I ran a small team for two years. I enjoy clear docs.";
    const sent: { before: string; span: string; after: string; evidence: string }[] = [];
    const aim = vi.fn(async (_d: Dials, before: string, span: string, after: string, evidence: string) => {
      sent.push({ before, span, after, evidence });
      return { text: "At Kestrel I moved billing to queues and cut costs by a third.", checks: [{ supported: true, unsupported: [] }] };
    });
    const kept: string[] = [];
    const axes = vi.fn(async (): Promise<CoverAxes> => ({ axes: [{ id: 0, label: "Queues", source: "requirement", value: 0.2, headroom: 0.8, para: 0, para_value: 0.2,
      evidence: [{ bullet_id: "b7", text: "Moved billing to queues, cutting costs by a third." }] }], gaps: [], dead_band: 0.05 }));
    render(<SpaceshipWriter write={async function* () { /* saved */ }} base={BASE} initial={LETTER} axes={axes} aim={aim}
      keep={async (t) => { kept.push(t); }} filename="aim-test" />);
    const knob = await screen.findByRole("button", { name: /^Drag to read the letter/ });
    const u = (await import("@testing-library/user-event")).default.setup();
    knob.focus();
    await u.keyboard("{ArrowLeft}".repeat(6));
    await tool(u, "Lock"); // marks the middle sentence (lock, then unlock)
    await tool(u, "Unlock");
    const pick = await screen.findByRole("region", { name: "Selected sentence" });
    const option = await within(pick).findByRole("button", { name: /Moved billing to queues/ });
    await u.click(option);
    await waitFor(() => expect(kept).toHaveLength(1));
    expect(sent[0]).toMatchObject({ span: "At Kestrel I ran a small team for two years.", evidence: "bullet:b7" });
    const after = kept[0];
    expect(after).toBe("I ship Go services. At Kestrel I moved billing to queues and cut costs by a third. I enjoy clear docs.");
    // Before and after, in place, with Undo.
    const swapped = within(pick).getByRole("status", { name: "Swapped" });
    expect(within(swapped).getByText("At Kestrel I ran a small team for two years.")).toBeInTheDocument();
    await u.click(within(swapped).getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(kept.at(-1)).toBe(LETTER));
  }, 20000);
});

describe("cover v4 D2: requirement cards", () => {
  it("Swap evidence rewrites the requirement's paragraph with the chosen CV line, the rest unchanged", async () => {
    const LETTER = "The Platform role at Example Co matches my work.\n\nIn my last role I ran a fleet of Go services.\n\nI would like to talk.";
    const axes = vi.fn(async (): Promise<CoverAxes> => ({ axes: [{ id: 0, label: "Go services", source: "requirement", value: 0.2, headroom: 0.8, para: 1, para_value: 0.3,
      evidence: [{ bullet_id: "b1", text: "Built a Go job scheduler." }, { bullet_id: "b2", text: "Ran 40 Go services on Kubernetes." }] }], gaps: [], dead_band: 0.05 }));
    const sent: { span: string; evidence: string }[] = [];
    const aim = vi.fn(async (_d: Dials, _b: string, span: string, _a: string, evidence: string) => {
      sent.push({ span, evidence });
      return { text: "In my last role I ran 40 Go services on Kubernetes." };
    });
    const kept: string[] = [];
    render(<SpaceshipWriter write={async function* () { /* saved */ }} base={BASE} initial={LETTER} axes={axes} aim={aim} lean={async () => ({})} keep={async (t) => { kept.push(t); }} filename="swap-test" />);
    const u = (await import("@testing-library/user-event")).default.setup();
    const card = await screen.findByRole("article", { name: "Go services" });
    await u.click(within(card).getByRole("button", { name: "Swap evidence" }));
    await u.click(within(card).getByRole("button", { name: "Ran 40 Go services on Kubernetes." }));
    await waitFor(() => expect(kept).toHaveLength(1));
    expect(sent[0]).toEqual({ span: "In my last role I ran a fleet of Go services.", evidence: "bullet:b2" });
    expect(kept[0]).toBe("The Platform role at Example Co matches my work.\n\nIn my last role I ran 40 Go services on Kubernetes.\n\nI would like to talk.");
    expect(within(screen.getByRole("region", { name: "Swapped" })).getByText("In my last role I ran a fleet of Go services.")).toBeInTheDocument();
  });
});

describe("cover v4 D3: grounding on hover", () => {
  it("names the flag first, else the CV line and requirement, else the fact and its source", async () => {
    const { groundOf } = await import("../components/cover/SpaceshipWriter");
    const facts = [{ text: "Fernhill serves 4 billion lookups a day.", sources: [{ title: "example.com", url: "https://example.com/a" }] }];
    expect(groundOf(0, [[0, 'Not in your CV or the ad: "Rust"']], { bullet: "Built X." }, facts, "s")).toMatch(/Rust/);
    expect(groundOf(1, [], { bullet: "Built a Go job scheduler.", req: "Go services" }, facts, "I built a scheduler.")).toBe("From your CV: Built a Go job scheduler.\nAnswers: Go services");
    expect(groundOf(2, [], undefined, facts, "Fernhill serves 4 billion lookups a day, which I would help scale.")).toMatch(/^Company fact: .*\(example\.com\)$/);
    expect(groundOf(3, [], { bullet: null }, [], "Hello there.")).toBe("No CV line found close to this sentence.");
  });
});

describe("cover v4 Sound: each cover action calls cue()", () => {
  const SPACE = 80; // over the 60 ms spacing, so each cue is heard on its own
  const pause = () => new Promise((r) => setTimeout(r, SPACE));

  it("lock, unlock, evidence swap, reject (undo), claim flagged, rewrite landed, limit reached", async () => {
    const { heard } = await import("../lib/sound/engine");
    await pause(); // past the spacing window of the previous test's last cue
    heard.length = 0;
    const LETTER = "I ship Go services. At Kestrel I ran a team. I enjoy clear docs.";
    const axes = vi.fn(async (): Promise<CoverAxes> => ({ axes: [{ id: 0, label: "Queues", source: "requirement", value: 0.2, headroom: 0.8, para: 0, para_value: 0.2,
      evidence: [{ bullet_id: "b7", text: "Moved billing to queues." }] }], gaps: [], dead_band: 0.05 }));
    const aim = vi.fn(async () => ({ text: "At Kestrel I moved billing to queues.", checks: [{ supported: true, unsupported: [] }] }));
    let pass = 0;
    const write = async function* (): AsyncGenerator<CoverEvent> {
      pass++;
      if (pass === 1) {
        yield { type: "token", text: " I would like to talk." };
        yield { type: "claim", sentence: 3, ok: false, reason: 'Not in your CV or the ad: "talk"' };
        await pause();
        yield { type: "done" };
        return;
      }
      throw new ApiRequestError(429, "letters", "all 15 of today's letters are used");
    };
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} axes={axes} aim={aim} keep={async () => {}} filename="sound-test"
      initialChecks={[{ supported: true, unsupported: [] }, { supported: false, unsupported: ["a team"] }, { supported: true, unsupported: [] }]} />);
    const u = (await import("@testing-library/user-event")).default.setup();
    const knob = await screen.findByRole("button", { name: /^Drag to read the letter/ });
    knob.focus();
    await u.keyboard("{ArrowLeft}".repeat(5));
    await tool(u, "Lock");
    await pause();
    await tool(u, "Unlock");
    await pause();
    const pick = await screen.findByRole("region", { name: "Selected sentence" });
    await u.click(await within(pick).findByRole("button", { name: /Moved billing to queues/ }));
    await waitFor(() => expect(heard).toContain("evidenceSwap"));
    await pause();
    await u.click(within(pick).getByRole("button", { name: "Undo" }));
    await pause();
    // A rewrite past the knob lands; the next one hits the letters limit.
    knob.focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}");
    await steerByAdPhrase("queues");
    await waitFor(() => expect(heard).toContain("rewriteLanded"), { timeout: 4000 });
    await pause();
    knob.focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}");
    await steerByAdPhrase("billing");
    await waitFor(() => expect(heard).toContain("limitReached"), { timeout: 4000 });
    const got = heard.filter((n) => n !== "word"); for (const name of ["lock", "unlock", "evidenceSwap", "reject", "claimFlagged", "rewriteLanded", "limitReached"]) expect(got).toContain(name);
  }, 20000);

  it("the spacing gate: two cover cues within 60 ms are one sound", async () => {
    const { heard } = await import("../lib/sound/engine");
    const { sounds } = await import("../lib/spaceship/sounds");
    heard.length = 0;
    await pause();
    sounds.lock(0);
    sounds.unlock(0);
    expect(heard.filter((n) => n === "lock" || n === "unlock")).toEqual(["lock"]);
  });
});

describe("the bar #5: paragraph versions in place", () => {
  it("asks once, shows version 1 in the letter, flips with arrows, Keep original restores, Use keeps", async () => {
    const LETTER = "Opening line here.\n\nI built Go services. I ran billing.\n\nClosing line.";
    const alts = vi.fn(async () => ({ alts: ["I ran billing. I built Go services.", "Billing was mine. I built Go services."] }));
    const kept: string[] = [];
    render(<SpaceshipWriter write={async function* () { /* saved */ }} base={BASE} initial={LETTER} alts={alts} keep={async (t) => { kept.push(t); }} filename="alts-test" />);
    const u = (await import("@testing-library/user-event")).default.setup();
    const knob = await screen.findByRole("button", { name: /^Drag to read the letter/ });
    knob.focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    await tool(u, "Lock");
    await tool(u, "Unlock");
    const pick = await screen.findByRole("region", { name: "Selected sentence" });
    await u.click(within(pick).getByRole("button", { name: "Other versions of this paragraph" }));
    const group = await within(pick).findByRole("group", { name: "Paragraph versions" });
    // The whole letter shown (End on the knob), so the paragraph in place can be read.
    const text = () => { knob.focus(); return u.keyboard("{End}").then(() => screen.getByTestId("cover-text").textContent!.replace(/\s+/g, " ")); };
    expect(await within(group).findByText("Version 1 of 2")).toBeInTheDocument();
    expect(await text()).toContain("Opening line here. I ran billing. I built Go services. Closing line.");
    expect(within(group).getByText("Version 1 of 2")).toBeInTheDocument();
    await u.keyboard("{ArrowRight}");
    expect(await text()).toContain("Billing was mine. I built Go services.");
    await u.keyboard("{ArrowRight}");
    expect(within(group).getByText("Original")).toBeInTheDocument();
    expect(await text()).toContain("I built Go services. I ran billing.");
    await u.keyboard("{ArrowRight}");
    await u.click(within(group).getByRole("button", { name: "Use" }));
    await waitFor(() => expect(kept).toHaveLength(1));
    expect(kept[0]).toBe("Opening line here.\n\nI ran billing. I built Go services.\n\nClosing line.");
    expect(alts).toHaveBeenCalledTimes(1);
  }, 20000);
});

describe("the bar #7: memory of chosen evidence", () => {
  it("remembers a bullet swap, forgets it on undo, and ranks by how often it was chosen", async () => {
    const m = await import("../lib/covermemory");
    localStorage.removeItem("wl.cover.memory");
    m.remember("bullet:b7"); m.remember("bullet:b2"); m.remember("bullet:b2"); m.remember("fact:0");
    expect(m.preferred()).toEqual(["b2", "b7"]);
    m.forget("bullet:b2"); m.forget("bullet:b2");
    expect(m.preferred()).toEqual(["b7"]);
  });

  it("a first draft sends them; a rewrite past the knob does not", async () => {
    const m = await import("../lib/covermemory");
    const { coverSource } = await import("../lib/coverstream");
    localStorage.removeItem("wl.cover.memory");
    m.remember("bullet:b7");
    const bodies: unknown[] = [];
    const open = async (_p: string, _s: AbortSignal, body: unknown) => { bodies.push(body); return new ReadableStream<Uint8Array>({ start: (c) => c.close() }); };
    const ac = new AbortController();
    for await (const _ of coverSource(open as never, "ev1", BASE, "", 0, ac.signal)) { /* drain */ }
    for await (const _ of coverSource(open as never, "ev1", BASE, "One. Two.", 1, ac.signal)) { /* drain */ }
    expect((bodies[0] as { prefer?: string[] }).prefer).toEqual(["b7"]);
    expect((bodies[1] as { prefer?: string[] }).prefer).toBeUndefined();
    localStorage.removeItem("wl.cover.memory");
  });
});

describe("cover v4 D1: the outline before prose", () => {
  const OUTLINE = {
    outline: [
      { requirement: "Go services", bullets: [{ bullet_id: "b1", text: "Built a Go job scheduler." }, { bullet_id: "b2", text: "Ran billing on queues." }], fact: -1 },
      { requirement: "Feature stores", bullets: [{ bullet_id: "b3", text: "Built a feature store." }], fact: 0 },
      { requirement: "Kubernetes", bullets: [{ bullet_id: "b4", text: "Moved services onto Kubernetes." }], fact: -1 },
    ],
    facts: ["Fernhill serves 4 billion lookups a day."],
  };

  it("swaps a CV line, moves and removes a paragraph, then writes the plan it shows", async () => {
    const { OutlinePanel } = await import("../components/cover/OutlinePanel");
    const { planOf } = await import("../lib/cover");
    const wrote: unknown[] = [];
    render(<OutlinePanel outline={OUTLINE} onWrite={(o) => wrote.push(planOf(o))} />);
    const u = (await import("@testing-library/user-event")).default.setup();
    const first = screen.getByRole("article", { name: "Paragraph 2: Go services" });
    await u.selectOptions(within(first).getByRole("combobox", { name: "CV line" }), "b2");
    await u.click(screen.getByRole("button", { name: "Move paragraph 4 up" }));
    await u.click(screen.getByRole("button", { name: "Remove paragraph 4" }));
    await u.click(screen.getByRole("button", { name: "Write this letter" }));
    expect(wrote).toEqual([[{ requirement: "Go services", bullet: "b2", fact: -1 }, { requirement: "Kubernetes", bullet: "b4", fact: -1 }]]);
  });

  it("the plan goes with the job's first draft only", async () => {
    const { setPlan } = await import("../lib/covermemory");
    const { coverSource } = await import("../lib/coverstream");
    setPlan("ev9", [{ requirement: "Go services", bullet: "b2", fact: -1 }]);
    const bodies: { plan?: unknown }[] = [];
    const open = async (_p: string, _s: AbortSignal, body: unknown) => { bodies.push(body as { plan?: unknown }); return new ReadableStream<Uint8Array>({ start: (c) => c.close() }); };
    const ac = new AbortController();
    for await (const _ of coverSource(open as never, "ev9", BASE, "", 0, ac.signal)) { /* drain */ }
    for await (const _ of coverSource(open as never, "ev9", BASE, "One. Two.", 1, ac.signal)) { /* drain */ }
    for await (const _ of coverSource(open as never, "other", BASE, "", 0, ac.signal)) { /* drain */ }
    expect(bodies.map((b) => b.plan)).toEqual([[{ requirement: "Go services", bullet: "b2", fact: -1 }], undefined, undefined]);
    setPlan("ev9", null);
  });
});

describe("cover v4 F: emphasis", () => {
  const E = (o: Partial<import("../lib/coveremphasis").Emphasis> = {}) => ({ id: "e" + Math.random(), span: "moved billing to queues", gist: "reliable payments", source: "cv" as const, strength: 2, pinned: false, revs: 0, low: 0.1, high: 0.6, ...o });

  it("decays 0.7 per full rewrite unless pinned, and weight follows strength", async () => {
    const m = await import("../lib/coveremphasis");
    const e = E({ strength: 3 });
    expect(m.weightOf(e)).toBe("motif");
    const once = m.decayed([e])[0], twice = m.decayed(m.decayed([e]))[0];
    expect(m.weightOf(once)).toBe("thread"); // 2.1
    expect(m.weightOf(twice)).toBe("touch"); // 1.47
    expect(m.weightOf(m.decayed([{ ...e, pinned: true }])[0])).toBe("motif");
    expect(m.licence(E({ source: "ad" }))).toBe("angle only");
  });

  it("keeps live strength within the budget by fading the oldest; skips a theme already on target", async () => {
    const m = await import("../lib/coveremphasis");
    let list: import("../lib/coveremphasis").Emphasis[] = [E({ strength: 3, span: "a" })];
    list = m.addWithin(list, E({ strength: 2, span: "b" }));
    expect(list.reduce((s, x) => s + m.effective(x), 0)).toBeLessThanOrEqual(m.BUDGET);
    expect(list[0].strength).toBe(2);
    const meters = [[0.9, 0.1], [0.1, 0.1]];
    expect(m.themesOf(list, meters, 0).map((t) => t.span)).toEqual(["b"]);
    expect(m.themesOf(list, meters, 1).map((t) => t.span)).toEqual(["a", "b"]);
  });

  it("highlight to emphasise: one gist call, the panel shows its licence, meters, and rewrites carry THEMES", async () => {
    const LETTER = "I ship Go services.\n\nAt Kestrel I moved billing to queues.\n\nI enjoy clear docs.";
    const gist = vi.fn(async () => ({ gist: "reliable payments", low: 0.1, high: 0.6 }));
    const meter = vi.fn(async () => [[0.1, 0.8, 0.0]]);
    localStorage.removeItem("wl.cover.emph.cover-ev7");
    render(<SpaceshipWriter write={async function* () { /* saved */ }} base={BASE} initial={LETTER} gist={gist} meter={meter} filename="cover-ev7" keep={async () => {}} />);
    const u = (await import("@testing-library/user-event")).default.setup();
    const knob = await screen.findByRole("button", { name: /^Drag to read the letter/ });
    knob.focus();
    await u.keyboard("{End}" + "{ArrowLeft}".repeat(3));
    await tool(u, "Lock");
    await tool(u, "Unlock");
    const pick = await screen.findByRole("region", { name: "Selected sentence" });
    await u.click(within(pick).getByRole("button", { name: "Emphasise" }));
    const panel = await screen.findByRole("region", { name: "Emphasis" });
    expect(within(panel).getByText("reliable payments")).toBeInTheDocument();
    expect(within(panel).getByText("fact")).toBeInTheDocument();
    expect(gist).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(within(panel).getAllByRole("meter")).toHaveLength(3));
    const { themesFor } = await import("../lib/coveremphasis");
    // Paragraph 2 is on target (0.8 >= 0.55, thread): a rewrite there goes without the theme; paragraph 1 carries it.
    expect(themesFor("ev7", 1)).toEqual([]);
    expect(themesFor("ev7", 0)[0]).toMatchObject({ gist: "reliable payments", source: "letter", weight: "thread" });
    await u.click(within(panel).getByRole("button", { name: "Remove reliable payments" }));
    expect(screen.queryByRole("region", { name: "Emphasis" })).toBeNull();
  }, 20000);
});


describe("live 2026-12-04: model text that echoes the prompt never goes into the letter", () => {
  it("drops JSON keys, escapes and the next paragraph's start", async () => {
    const { echoesPrompt } = await import("../components/cover/SpaceshipWriter");
    const after = "\n\nSpeechmatics offers products like Ursa, a speech-to-text engine.";
    expect(echoesPrompt('I wrote tests." , "after": "\\n\\nSpeechmatics offers', after)).toBe(true);
    expect(echoesPrompt("I wrote tests. Speechmatics offers products like Ursa, a speech-to-text engine.", after)).toBe(true);
    expect(echoesPrompt("Pytest suites for the fraud engine were mine.", after)).toBe(false);
  });
});

describe("live 2026-12-04: a refused save is said, not dropped", () => {
  it("shows Not saved with the api's reason when keep fails", async () => {
    const LETTER = "Opening line here.\n\nI built Go services. I ran billing.\n\nClosing line.";
    const alts = vi.fn(async () => ({ alts: ["I ran billing. I built Go services."] }));
    const keep = vi.fn(async () => { throw new ApiRequestError(400, "invalid", "the text is longer than 8000 bytes"); });
    render(<SpaceshipWriter write={async function* () { /* saved */ }} base={BASE} initial={LETTER} alts={alts} keep={keep} filename="unsaved-test" />);
    const u = (await import("@testing-library/user-event")).default.setup();
    const knob = await screen.findByRole("button", { name: /^Drag to read the letter/ });
    knob.focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    await tool(u, "Lock");
    await tool(u, "Unlock");
    const pick = await screen.findByRole("region", { name: "Selected sentence" });
    await u.click(within(pick).getByRole("button", { name: "Other versions of this paragraph" }));
    const group = await within(pick).findByRole("group", { name: "Paragraph versions" });
    await u.click(within(group).getByRole("button", { name: "Use" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Not saved: the text is longer than 8000 bytes.");
  }, 20000);
});
