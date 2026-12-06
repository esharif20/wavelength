import { StrictMode } from "react";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { server } from "./server";
import { http, HttpResponse } from "msw";
import { ApiRequestError } from "../lib/api";
import type { InboxItem } from "../lib/jobtypes";
import { API } from "./fixtures";
import { App } from "../App";
import { SessionProvider } from "../lib/session";
import { devAuth } from "../lib/auth";
import type { LiveSource } from "../lib/feed";
import { createSampleStore } from "../lib/jobstore";
import { litRoles, shownSel, TYPE_PAUSE_MS } from "../components/jobs/SearchView";
import type { JobsApi } from "../lib/jobsapi";
import { jobHandlers } from "../mock/jobs";
import { parseBullets, substitute } from "../lib/tex";
import { SAMPLE_TAILORINGS, SAMPLE_TEX } from "../lib/jobsample";
import { steerTargets } from "../lib/tailorv2";
import { openMore } from "./more";
import { browserPush, fakePush, setPushPlatform } from "../lib/push";
import { clearCached } from "../lib/searchcache";
import { replayTour } from "../components/jobs/JobsTour";
import { askHref } from "../components/jobs/RoleFamilies";
import { heard, setSoundOn } from "../lib/sound/engine";
import { resetTailorSoundGate } from "../components/jobs/TailorEditor";
import { resetCoverage } from "../components/jobs/CoverageLine";
import { steerByAdPhrase } from "./knobgesture";

/** Cover feel 3: V is not a key; the tray's Endings chip opens the endings for the sentence at the knob. */
const openEndings = async (stage: HTMLElement) => {
  await waitFor(() => expect(stage.querySelector<HTMLButtonElement>('[data-chip="endings"]')?.hidden).toBe(false));
  await act(async () => { stage.querySelector<HTMLButtonElement>('[data-chip="endings"]')!.click(); });
};

const live: LiveSource = { deliveries: () => () => {}, runs: () => () => {} };
let store: JobsApi;
let log: { m: string; path: string; body?: unknown }[];

/** The owner (dev auth) at a hash route, with the Job Radar api answered over HTTP by a fresh sample store. */
async function at(hash: string, prep?: (s: JobsApi) => Promise<unknown>, strict = false) {
  store = createSampleStore();
  if (prep) await prep(store);
  log = [];
  server.use(...jobHandlers(API, () => store, (m, path, body) => log.push({ m, path, body })));
  location.hash = hash;
  const app = <SessionProvider auth={devAuth} live={live}><App /></SessionProvider>;
  render(strict ? <StrictMode>{app}</StrictMode> : app);
}
/** The inbox's jobs, without the hiring-soon cards that ride along in it. */
const jobInbox = async () => {
  const i = await store.inbox();
  return { ...i, top: i.top.filter((x) => x.kind !== "hiring_soon"), below: { ...i.below, items: i.below.items.filter((x) => x.kind !== "hiring_soon") } };
};
/** The Today filters fold into one row (impeccable #5); open it before using them. */
const openFilters = async () => fireEvent.click(await screen.findByRole("button", { name: /^Filters/ }));
const sent = (m: string, path: string) => log.filter((c) => c.m === m && c.path === path);

describe("Radar switch", () => {
  it("moves from the Research Radar to the Job inbox and swaps the view links", async () => {
    await at("#/steer");
    const nav = screen.getAllByRole("navigation", { name: "Views" })[0];
    expect(within(nav).getByRole("link", { name: "Steer" })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole("radio", { name: "Job" }));
    await waitFor(() => expect(location.hash).toBe("#/jobs"));
    const nav2 = screen.getAllByRole("navigation", { name: "Views" })[0];
    expect(within(nav2).getByRole("link", { name: "Jobs" })).toBeInTheDocument();
    expect(within(nav2).queryByRole("link", { name: "Tailor" })).toBeNull();
    expect(within(nav2).queryByRole("link", { name: "Steer" })).toBeNull();
  });
});

describe("Profile onboarding", () => {
  it("while the CV uploads the stage says what is happening, not 'No CV yet'", async () => {
    await at("#/profile", (st) => st.deleteProfile());
    await screen.findByText("No CV yet");
    const file = new File([SAMPLE_TEX], "cv.tex", { type: "text/x-tex" });
    await userEvent.setup().upload(screen.getByLabelText("CV file (.tex)"), file);
    const stage = await screen.findByTestId("reading-cv");
    expect(stage).toHaveTextContent(/Uploading your CV|Reading your CV|Finding your skills|Filling your inbox/);
    expect(screen.queryByText("No CV yet")).toBeNull();
  });

  it("Watch a company finds its public board and says what it holds", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    const box = await screen.findByLabelText("Watch a company");
    const form = box.closest("form")!;
    await u.type(box, "Brindlewood");
    await u.click(within(form).getByRole("button", { name: "Watch" }));
    expect(await within(form).findByText("Brindlewood: 3 roles · watching")).toBeInTheDocument();
    expect(sent("POST", "/discover")[0].body).toEqual({ company: "Brindlewood" });
    await u.type(box, "Brindlewood");
    await u.click(within(form).getByRole("button", { name: "Watch" }));
    expect(await within(form).findByText("Brindlewood: already watched")).toBeInTheDocument();
    await u.clear(box);
    await u.type(box, "Nowhere Works");
    await u.click(within(form).getByRole("button", { name: "Watch" }));
    expect(await within(form).findByText("No public board found")).toBeInTheDocument();
  });

  it("uploads a .tex, shows the parsed bullets, and the setup steps tick", async () => {
    await at("#/profile", (s) => s.deleteProfile());
    expect(await screen.findByText("No CV yet")).toBeInTheDocument();
    const file = new File([SAMPLE_TEX], "cv.tex", { type: "text/x-tex" });
    await userEvent.setup().upload(screen.getByLabelText("CV file (.tex)"), file);
    expect(await screen.findByText("Read 10 bullets from cv.tex.")).toHaveAttribute("role", "status");
    expect(sent("POST", "/profile/cv")[0].body).toEqual({ tex: SAMPLE_TEX });
    await userEvent.setup().click(await screen.findByRole("tab", { name: "What we read" }));
    expect(screen.getByText(/^10 bullets$/)).toBeInTheDocument();
  });

  it("rejects a file that is not .tex without sending it", async () => {
    await at("#/profile", (s) => s.deleteProfile());
    await screen.findByText("No CV yet");
    await userEvent.setup({ applyAccept: false }).upload(screen.getByLabelText("CV file (.tex)"), new File(["x"], "cv.pdf"));
    expect(await screen.findByRole("alert")).toHaveTextContent("isn't a .tex file");
    expect(sent("POST", "/profile/cv")).toHaveLength(0);
  });

  it("PATCHes stretch from the keyboard; Stretch scales the interests and there is no target role box", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    const dial = await screen.findByRole("slider", { name: "Stretch" });
    expect(dial).toHaveAttribute("aria-valuetext", "No interests to stretch yet");
    expect(screen.queryByLabelText("Target role")).toBeNull();
    dial.focus();
    await u.keyboard("{ArrowRight}");
    await waitFor(() => expect(sent("PATCH", "/profile").map((c) => c.body)).toContainEqual({ stretch: 0.35 }));
  });

  it("S4: the Add a dial popover ranks dials by how many of the top 10 each would move, with no model call", async () => {
    await at("#/jobs");
    // The dials live under the stage's Steer tab once a job is picked.
    const stage = await screen.findByRole("region", { name: "Job stage" });
    fireEvent.click(await within(stage).findByRole("tab", { name: "Steer" }, { timeout: 6000 }));
    const add = await within(stage).findByRole("button", { name: /Add a dial/ });
    if (add.getAttribute("aria-expanded") === "false") fireEvent.click(add);
    const box = await screen.findByRole("region", { name: "Dials that would change your top 10" }, { timeout: 6000 });
    const rows = await within(box).findAllByRole("listitem", {}, { timeout: 6000 });
    const n = rows.map((r) => Number(r.textContent!.match(/moves (\d+) of 10/)![1]));
    expect(n.length).toBeGreaterThan(0);
    expect(n.every((x) => x > 0 && x <= 10)).toBe(true);
    expect([...n].sort((a, b) => b - a)).toEqual(n);
    // Measured from the inbox's dots: nothing but reads was sent for it.
    expect(log.filter((c) => c.m !== "GET" && /inbox|spokes|cover|tailor/.test(c.path))).toEqual([]);
  });

  it("proposes interests from a sentence and saves one only when it is added", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    await u.type(await screen.findByRole("textbox", { name: "Open to" }), "mainly platform engineering, maybe frontend, grad roles");
    await u.click(screen.getByRole("button", { name: "Propose" }));
    const list = await screen.findByRole("list", { name: "Proposed interests" });
    expect(sent("POST", "/profile/aim/propose").map((c) => c.body)).toEqual([{ text: "mainly platform engineering, maybe frontend, grad roles" }]);
    expect(sent("POST", "/profile/spokes")).toHaveLength(0);
    const pe = within(list).getByRole("listitem", { name: "platform engineering" });
    expect(within(pe).getByRole("button", { name: "Primary" })).toHaveAttribute("aria-pressed", "true");
    await u.click(within(pe).getByRole("button", { name: "Add platform engineering" }));
    await waitFor(() => expect(sent("POST", "/profile/spokes").map((c) => c.body)).toEqual([{ label: "platform engineering" }]));
    await waitFor(() => expect(sent("PATCH", "/profile").at(-1)?.body).toMatchObject({ weights: { "own:platform-engineering": 0.35 } }));
  });

  it("deletes my data after a confirmation and returns to the empty profile", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Delete my data" }));
    expect(sent("DELETE", "/profile")).toHaveLength(0);
    await u.click(screen.getByRole("button", { name: "Delete everything" }));
    expect(await screen.findByText("No CV yet")).toBeInTheDocument();
    expect(sent("DELETE", "/profile")).toHaveLength(1);
  });

  it("sends every Job view to the profile while there is no CV", async () => {
    await at("#/queue", (s) => s.deleteProfile());
    expect(await screen.findByText("No CV yet")).toBeInTheDocument();
  });
});

describe("tex helpers", () => {
  it("parses Jake's bullets and substitutes only bullet text, escaping specials", () => {
    const bullets = parseBullets(SAMPLE_TEX);
    expect(bullets).toHaveLength(10);
    const b = bullets[0];
    const lines = substitute(SAMPLE_TEX, { [b.id]: b.text }, { [b.id]: "Cut costs by 50% & more" });
    const changed = lines.filter((l) => l.changed);
    expect(changed).toHaveLength(1);
    expect(changed[0].text).toContain("Cut costs by 50\\% \\& more");
    expect(lines.filter((l) => !l.changed).map((l) => l.text).join("\n")).toBe(
      SAMPLE_TEX.split("\n").filter((_, i) => i !== changed[0].n - 1).join("\n"));
  });
});

describe("Job workbench", () => {
  const rows = () => within(screen.getByRole("list", { name: "Picked for you" })).queryAllByRole("button");
  const why = () => screen.getByRole("region", { name: "Job overview" });
  const stage = () => screen.getByRole("region", { name: "Job stage" });
  /** The first pick nobody has kept or skipped yet. */
  const fresh = async () => {
    const i = await jobInbox();
    return [...i.top, ...i.below.items].find((x) => !x.application || x.application.state === "new")!;
  };
  /** Selects a job, opening the fold when it sits below the line. */
  const pick = async (title: string) => {
    const u = userEvent.setup();
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    if (!screen.queryByRole("button", { name: new RegExp(title) })) await u.click(screen.getByRole("button", { name: /Below the line/ }));
    await u.click(screen.getByRole("button", { name: new RegExp(title) }));
  };
  const listed = () => screen.getAllByRole("button", { name: / ago/ }).length;

  it("lists today's picks, folds the rest below the line, and maps the job's requirements to my bullets", async () => {
    await at("#/jobs");
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    const inbox = await jobInbox();
    expect(rows()).toHaveLength(inbox.top.length);
    expect(rows()[0]).toHaveAttribute("aria-pressed", "true");
    const fold = screen.getByRole("button", { name: `Below the line (${inbox.below.items.length})` });
    expect(fold).toHaveAttribute("aria-expanded", "false");
    await userEvent.setup().click(fold);
    expect(fold).toHaveAttribute("aria-expanded", "true");
    expect(within(screen.getByRole("list", { name: "Below the line" })).getAllByRole("button")).toHaveLength(inbox.below.items.length);
    // The first pick opens on Steer; the Fit tab maps each requirement to the bullet that meets it.
    await userEvent.setup().click(within(stage()).getByRole("tab", { name: "Why it fits" }));
    // Every requirement is a numbered row with its state (FitMap tests cover the order and the three states).
    const fit = inbox.top[0].requirement_fit!;
    expect(within(stage()).getByRole("list", { name: "Requirements" }).children).toHaveLength(fit.length);
    expect(within(stage()).getByRole("heading", { name: "Not covered by your CV" })).toBeInTheDocument();
  });

  it("shows no interest label the api withheld for a field mismatch, and guesses one only for an item without dots", async () => {
    for (const dotted of [true, false]) {
      await at("#/jobs", async (s) => {
        const { spoke } = await s.addSpoke("robotics");
        await s.patchProfile({ weights: { ...(await s.getProfile()).weights, [spoke.id]: 0.5 } });
        const inbox = s.inbox.bind(s);
        // As the api for a QA role: the robotics spoke adds to the score but its fields leave out software, so no label.
        const strip = (x: InboxItem): InboxItem => ({ ...x, matched_spoke: undefined, matched_interest: undefined,
          contributions: { ...x.contributions, [spoke.id]: 0.2 }, dots: dotted ? x.dots ?? { ed: [], bd: [] } as unknown as InboxItem["dots"] : undefined });
        s.inbox = async () => { const i = await inbox(); return { ...i, top: i.top.map(strip), below: { ...i.below, items: i.below.items.map(strip) } }; };
      });
      const u = userEvent.setup();
      await u.click(await within(await screen.findByRole("region", { name: "Job stage" })).findByRole("tab", { name: "Why it fits" }));
      await within(await screen.findByRole("region", { name: "Job overview" })).findByRole("slider", { name: "Stretch" });
      if (dotted) expect(screen.queryByTestId("interest")).toBeNull();
      else expect(await screen.findByTestId("interest")).toHaveTextContent("robotics");
      cleanup();
    }
  });

  it("says the list is re-ranking from a Stretch release until the api's list lands (lag trace: ~4 s on live)", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    await u.click(await within(await screen.findByRole("region", { name: "Job stage" })).findByRole("tab", { name: "Why it fits" }));
    const whyPanel = await screen.findByRole("region", { name: "Job overview" });
    const dial = await within(whyPanel).findByRole("slider", { name: "Stretch" });
    dial.focus();
    await u.keyboard("{ArrowRight}");
    await waitFor(() => expect(dial).toHaveAttribute("aria-busy", "true"));
    expect(await screen.findByTestId("rerank-status")).toHaveTextContent(/Re-ranking/);
    await waitFor(() => expect(screen.queryByTestId("rerank-status")).toBeNull());
    expect(dial).not.toHaveAttribute("aria-busy");
  });

  it("re-ranks the list live during a Stretch drag, from the dots, before the api answers", async () => {
    // An own interest spoke at +0.5: Stretch scales it (w·(1+s)), so rows that lean on it gain as Stretch rises.
    let hold = false;
    await at("#/jobs", async (s) => {
      const { spoke } = await s.addSpoke("robotics software");
      await s.patchProfile({ weights: { ...(await s.getProfile()).weights, [spoke.id]: 0.5 } });
      const patch = s.patchProfile.bind(s);
      s.patchProfile = (b) => (hold ? new Promise(() => {}) : patch(b));
    });
    const u = userEvent.setup();
    await u.click(await within(await screen.findByRole("region", { name: "Job stage" })).findByRole("tab", { name: "Why it fits" }));
    const scores = () => [...document.querySelectorAll("li[data-flip]")].map((li) => `${li.getAttribute("data-flip")}=${li.querySelector(".t-data")?.textContent}`).join(" ");
    await waitFor(() => expect(document.querySelectorAll("li[data-flip]").length).toBeGreaterThan(2));
    const before = scores();
    hold = true;
    const dial = await within(screen.getByRole("region", { name: "Job overview" })).findByRole("slider", { name: "Stretch" });
    dial.focus();
    await u.keyboard("{End}");
    // The PATCH never answers here, so any change on screen came from the browser's own re-rank.
    await waitFor(() => expect(scores()).not.toBe(before));
    expect(sent("GET", "/inbox")).toHaveLength(1);
  });

  it("opens the job the owner clicks while a released Stretch waits for the api's list", async () => {
    let hold = false;
    await at("#/jobs", async (s) => {
      const { spoke } = await s.addSpoke("robotics software");
      await s.patchProfile({ weights: { ...(await s.getProfile()).weights, [spoke.id]: 0.5 } });
      const patch = s.patchProfile.bind(s);
      s.patchProfile = (b) => (hold ? new Promise(() => {}) : patch(b));
    });
    const u = userEvent.setup();
    await u.click(await within(await screen.findByRole("region", { name: "Job stage" })).findByRole("tab", { name: "Why it fits" }));
    const open = () => document.querySelector("li[data-flip] button[aria-pressed='true']")?.closest("li")?.getAttribute("data-flip");
    await waitFor(() => expect(open()).toBeTruthy());
    const first = open();
    hold = true;
    const dial = await within(screen.getByRole("region", { name: "Job overview" })).findByRole("slider", { name: "Stretch" });
    dial.focus();
    await u.keyboard("{End}");
    await waitFor(() => expect(dial).toHaveAttribute("aria-busy", "true"));
    expect(open()).toBe(first);
    // The open job is pinned while steering (lib/pin.ts); the click must still win.
    const other = [...document.querySelectorAll<HTMLElement>("li[data-flip]")].find((li) => li.getAttribute("data-flip") !== first)!;
    await u.click(within(other).getByRole("button", { pressed: false }));
    await waitFor(() => expect(open()).toBe(other.getAttribute("data-flip")));
  });

  // final-4 N7: the job that opened by itself is still the one open after a release gives the list a new #1.
  it("keeps the open job after a released dial re-ranks a new job to the top", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const open = () => document.querySelector("li[data-flip] button[aria-pressed='true']")?.closest("li")?.getAttribute("data-flip");
    const first = () => document.querySelector("li[data-flip]")?.getAttribute("data-flip");
    await waitFor(() => expect(open()).toBeTruthy());
    const was = open();
    expect(first()).toBe(was);
    await u.click(within(await screen.findByRole("region", { name: "Job stage" })).getByRole("tab", { name: "Why it fits" }));
    const why = await screen.findByRole("region", { name: "Job overview" });
    // Pull Why's dials down one by one until the list has a new #1 (each release saves, and the api's list lands).
    for (const dial of (await within(why).findAllByRole("slider")).filter((d) => d.getAttribute("aria-label") !== "Stretch")) {
      dial.focus();
      await u.keyboard("{Home}");
      await waitFor(() => expect(screen.queryByTestId("rerank-status")).toBeNull());
      if (first() !== was) break;
    }
    expect(first()).not.toBe(was);
    expect(open()).toBe(was);
  });

  // final-5 R4: steering re-routes, it does not un-arrive jobs. Today (= ingest) never moves on a dial release.
  it("keeps the dock's Today count through dial releases that change the picks", async () => {
    // Today counts since local midnight and the sample's jobs are hours old: just after midnight it was 0. Midday,
    // Date only.
    const noon = new Date(); noon.setHours(13, 0, 0, 0);
    vi.useFakeTimers({ toFake: ["Date"], now: noon });
    onTestFinished(() => { vi.useRealTimers(); });
    await at("#/jobs");
    const u = userEvent.setup();
    const fig = (name: string) => within(screen.getByRole("list", { name: "Today's jobs" }).closest(".live")!.querySelector("dl")!).getByText(name).nextElementSibling!.textContent;
    const today = () => fig("Today");
    await waitFor(() => expect(document.querySelector("li[data-flip]")).toBeTruthy());
    await waitFor(() => expect(Number(today())).toBeGreaterThan(0));
    const was = today();
    expect(Number(fig("Good fits")) + Number(fig("Removed"))).toBeLessThanOrEqual(Number(was));
    await u.click(within(await screen.findByRole("region", { name: "Job stage" })).getByRole("tab", { name: "Why it fits" }));
    const why = await screen.findByRole("region", { name: "Job overview" });
    for (const dial of (await within(why).findAllByRole("slider")).filter((d) => d.getAttribute("aria-label") !== "Stretch")) {
      for (const key of ["{Home}", "{End}"]) {
        dial.focus();
        await u.keyboard(key);
        await waitFor(() => expect(screen.queryByTestId("rerank-status")).toBeNull());
        expect(today()).toBe(was);
        // final-6 F1: the three figures count one set, so Good fits and Removed never add past Today.
        expect(Number(fig("Good fits")) + Number(fig("Removed"))).toBeLessThanOrEqual(Number(today()));
      }
    }
  }, 30000);

  it("explains the score exactly: the parts add up to it", async () => {
    await at("#/jobs");
    const top = (await jobInbox()).top[0];
    const whyPanel = await screen.findByRole("region", { name: "Job overview" });
    // Jobs redesign: the verdict as one pill, then the job's facts; the reasons and numbers one click each.
    expect(await within(whyPanel).findByTestId("match-label")).toHaveTextContent(/^(Good|Stretch|Not a fit)$/);
    expect(within(whyPanel).getByLabelText("About this job")).toHaveTextContent(/Match.*of 100.*needs/);
    expect(within(whyPanel).queryByRole("list", { name: "Why this score" })).toBeNull();
    // JR-67: the three CV bullets that back the job, one click away (spaceship-gap #4).
    await userEvent.setup().click(within(whyPanel).getByRole("button", { name: /Reasons and evidence/ }));
    expect(within(whyPanel).getByRole("list", { name: "Why this score" })).toBeInTheDocument();
    expect(within(whyPanel).getByRole("list", { name: "Your strongest evidence" }).children).toHaveLength(3);
    await userEvent.setup().click(within(whyPanel).getByRole("button", { name: /^The maths/ }));
    const sum = await within(whyPanel).findByLabelText(/^Score \d/);
    const parts = Object.values(top.contributions).reduce((a, b) => a + b, 0);
    expect(Math.abs(parts - top.score)).toBeLessThan(0.0015);
    expect(sum).toHaveTextContent(top.score.toFixed(3));
    expect(why()).toHaveTextContent("Needs 60 of 100 (bar 0.69");
  });

  // Identity layout (owner 2026-12-04): from a cold load, Steer is on the stage, the Live dock runs below, and the
  // writer is the job's action, one click, wide; no TRY row explains it.
  it("identity layout: Steer first, no TRY row, and the writer opens wide and closes on Esc (not from a text field)", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    await screen.findByRole("region", { name: "Job stage" });
    expect(await within(stage()).findByRole("tab", { name: "Steer" })).toHaveAttribute("aria-selected", "true");
    expect(within(stage()).queryByRole("tab", { name: "Cover note" })).toBeNull();
    expect(screen.queryByRole("region", { name: "First run" })).toBeNull();
    expect(screen.getByRole("region", { name: "Live" })).toBeInTheDocument();
    const bench = document.querySelector(".bench.jobs")!;
    await u.click(await within(stage()).findByRole("button", { name: "Write note" }));
    expect(bench).toHaveClass("writing");
    expect(within(stage()).queryByRole("tablist", { name: "Stage view" })).toBeNull();
    // Esc typed in the letter box (in the Own model menu) stays in the letter.
    await u.click(await within(stage()).findByRole("button", { name: "Own model" }, { timeout: 4000 }));
    await u.click(await within(stage()).findByRole("button", { name: "Paste its letter" }));
    const box = await within(stage()).findByRole("textbox", { name: "Paste letter" });
    box.focus();
    await u.keyboard("{Escape}");
    expect(bench).toHaveClass("writing");
    (document.activeElement as HTMLElement).blur();
    await u.keyboard("{Escape}");
    expect(bench).not.toHaveClass("writing");
    // Back on the view the owner had.
    expect(within(stage()).getByRole("tab", { name: "Steer" })).toHaveAttribute("aria-selected", "true");
  });

  // Jobs redesign: the overview is one recipe (company, title, verdict pill, one line, facts), and the cover
  // preview under it opens the writer.
  it("Job overview: one verdict pill and the facts, and the cover preview opens the writer", async () => {
    await at("#/jobs");
    const panel = await screen.findByRole("region", { name: "Job overview" });
    expect(await within(panel).findAllByTestId("match-label")).toHaveLength(1);
    const facts = within(panel).getByLabelText("About this job");
    for (const k of ["Pay", "Posted", "Match"]) expect(within(facts).getByText(k)).toBeInTheDocument();
    expect(within(panel).getByText("A cover letter written from this job and your CV; steer it live.")).toBeInTheDocument();
    await userEvent.setup().click(await within(panel).findByRole("button", { name: "Open the cover note" }));
    expect(document.querySelector(".bench.jobs")).toHaveClass("writing");
    expect(screen.queryByRole("button", { name: "Open the cover note" })).toBeNull();
  });

  it("keeps a job: POSTs shortlist, the list stays, and Tailor CV opens the editor wide", async () => {
    await at("#/jobs");
    const job = await fresh();
    await pick(job.event.title);
    await waitFor(() => expect(location.hash).toBe(`#/jobs/${job.event_id}`));
    expect(within(stage()).getByRole("button", { name: "Tailor CV" })).toBeEnabled();
    const u = userEvent.setup();
    await u.click(within(why()).getByRole("button", { name: "Keep" }));
    await waitFor(() => expect(sent("POST", `/applications/${job.event_id}`)[0]?.body).toEqual({ state: "shortlist" }));
    // Keeping is triage: the list stays, and the writer is one click away (identity layout).
    expect(within(stage()).getByRole("button", { name: "Tailor CV" })).toHaveAttribute("aria-pressed", "false");
    await u.click(await within(stage()).findByRole("button", { name: "Tailor CV" }));
    expect(within(stage()).getByRole("button", { name: "Tailor CV" })).toHaveAttribute("aria-pressed", "true");
    expect(document.querySelector(".bench.jobs")).toHaveClass("writing");
    expect(await within(stage()).findByText("Choosing which bullets to rewrite")).toBeInTheDocument();
    // Tailor v2: no blind wait on a held dial; the stage says what it is doing and rows fill in as they are written.
    expect(within(stage()).queryByRole("slider", { name: "Me ↔ Job" })).toBeNull();
  });

  it("JR-64: Tailor CV on an unkept job keeps it, shows the loader, then tailors; Cover note does the same", async () => {
    await at("#/jobs");
    const job = await fresh();
    await pick(job.event.title);
    await waitFor(() => expect(location.hash).toBe(`#/jobs/${job.event_id}`));
    fireEvent.click(await within(stage()).findByRole("button", { name: "Write note" }));
    expect(within(stage()).getAllByText(/Keeping this job and writing your tailored bullets/).length).toBeGreaterThan(0);
    await waitFor(() => expect(sent("POST", `/applications/${job.event_id}`)[0]?.body).toEqual({ state: "shortlist" }));
    await waitFor(() => expect(within(stage()).getByRole("button", { name: "Write note" })).toHaveAttribute("aria-pressed", "true"));
    // Cover opens straight into the writer, drafting (final-3 F1/F5).
    expect(await within(stage()).findByTestId("cover-text")).toBeInTheDocument();
    expect(within(stage()).getByRole("button", { name: "Tailor CV" })).toBeEnabled();
  });

  it("skips with a one-tap reason, removes the row, and Undo brings it back", async () => {
    await at("#/jobs");
    const job = await fresh();
    const u = userEvent.setup();
    await pick(job.event.title);
    const n = listed();
    await u.click(within(why()).getByRole("button", { name: "Skip" }));
    await u.click(within(why()).getByRole("button", { name: "Too senior" }));
    await waitFor(() => expect(listed()).toBe(n - 1));
    expect(sent("POST", `/applications/${job.event_id}`)[0]?.body).toEqual({ state: "skipped", skip_reason: "too_senior" });
    expect(screen.getByText(`Skipped ${job.event.title}: Too senior.`)).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(sent("POST", `/applications/${job.event_id}`).map((c) => c.body)).toContainEqual({ state: "new" }));
    await waitFor(() => expect(listed()).toBe(n));
  });

  it("filters by posting age, and folds older open jobs", async () => {
    await at("#/jobs");
    await openFilters();
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    const inbox = await jobInbox();
    // The default window is 30 days by each posting's own date (JR-44).
    const posted = (x: { event: { published_at: string } }) => Date.now() - Date.parse(x.event.published_at);
    const items = [...inbox.top, ...inbox.below.items].filter((x) => x.kind !== "hiring_soon");
    const all = items.filter((x) => posted(x) <= 720 * 3600e3);
    const recent = all.filter((x) => posted(x) <= 72 * 3600e3);
    expect(recent.length).toBeLessThan(all.length);
    await userEvent.setup().click(screen.getByRole("button", { name: /Below the line/ }));
    await waitFor(() => expect(listed()).toBe(all.length));
    await userEvent.setup().click(screen.getByRole("radio", { name: "3 days" }));
    await waitFor(() => expect(listed()).toBe(recent.length));
    expect(screen.getByRole("button", { name: `Older, still open (${all.length - recent.length})` })).toBeInTheDocument();
  });

  it("saves role types to the profile's rules from the inbox chips", async () => {
    await at("#/jobs");
    await openFilters();
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    const chips = screen.getByRole("group", { name: "Role types" });
    await userEvent.setup().click(within(chips).getByRole("button", { name: "Graduate" }));
    await waitFor(() => expect(sent("PATCH", "/profile").at(-1)?.body).toMatchObject({ rules: { role_types: ["graduate"] } }));
    await waitFor(() => expect(within(screen.getByRole("group", { name: "Role types" })).getByRole("button", { name: "Graduate" })).toHaveAttribute("aria-pressed", "true"));
    // The save reloads the inbox and the log; let both land inside this test.
    await waitFor(() => expect(sent("GET", "/activity")).toHaveLength(2));
  });

  // final-3 F2: the dock and the list on the same screen agree: every pick the list shows reaches You in the dock,
  // fill or routed, whenever it was delivered.
  it("the Live dock counts every job the list picked as reaching you", async () => {
    await at("#/jobs");
    const list = await screen.findByRole("list", { name: "Picked for you" });
    await waitFor(() => expect(within(list).getAllByRole("listitem").length).toBeGreaterThan(0));
    const ids = within(list).getAllByRole("listitem").map((li) => li.getAttribute("data-flip"));
    const picked = ids.length;
    const dock = screen.getByRole("region", { name: "Live" });
    await waitFor(() => {
      const linked = within(within(dock).getByRole("list", { name: "Today's jobs" })).getAllByRole("link").map((a) => a.getAttribute("href"));
      for (const id of ids) expect(linked).toContain(`#/jobs/${id}`);
    });
    // The figures count today's arrivals (final-6 F1); every pick, from any day, still reaches You on the canvas (the
    // links above, and settle()).
    expect(picked).toBeGreaterThan(0);
  });

  it("the Live dock: open on load, today's jobs down the pipeline with three figures, each job a link, and the same jobs as a radar", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const dock = await screen.findByRole("region", { name: "Live" });
    // Identity layout: the dock is open from a cold load (no fold) and starts on the pipeline.
    expect(within(dock).queryByRole("button", { name: /^(Show|Hide)$/ })).toBeNull();
    // jsdom has no canvas: the dock is its label, its figures and its list of links.
    const pipe = await within(dock).findByRole("img", { name: /^Pipeline: \d+ jobs today through ingest, embedder, router, matcher, you$/ });
    const stats = within(dock).getByLabelText("Today");
    for (const w of ["Today", "Good fits", "Removed"]) expect(within(stats).getByText(w)).toBeInTheDocument();
    const n = Number(/(\d+) jobs today/.exec(pipe.getAttribute("aria-label")!)![1]);
    expect(within(dock).getByRole("list", { name: "Today's jobs" }).children.length).toBe(Math.min(40, n));
    await u.click(within(dock).getByRole("radio", { name: "Radar" }));
    expect(within(dock).getByRole("img", { name: /^Radar: \d+ jobs today, \d+ good fits, \d+ removed$/ })).toBeInTheDocument();
    expect(within(dock).getByLabelText("Today")).toBeInTheDocument();
    // No request of its own: it reads the inbox and /activity the page already has.
    expect(sent("GET", "/activity")).toHaveLength(1);
  });

  it("a removed job on the Live radar says why in two words, and Show anyway lists it and labels the rule wrong", async () => {
    // The dock lists today's jobs (since local midnight) and the sample's are hours old: just after midnight it had none
    // and this failed (CI and ready.sh at 00:1x). Midday, Date only.
    const noon = new Date(); noon.setHours(13, 0, 0, 0);
    vi.useFakeTimers({ toFake: ["Date"], now: noon });
    onTestFinished(() => { vi.useRealTimers(); });
    await at("#/jobs");
    const u = userEvent.setup();
    const dock = await screen.findByRole("region", { name: "Live" });
    const jobs = await within(dock).findByRole("list", { name: "Today's jobs" });
    const show = (await within(jobs).findAllByRole("button", { name: /^Show anyway: / }))[0];
    expect(show.closest("li")).toHaveTextContent(/ · [A-Z][a-z]+( [a-z]+)? Show anyway$/);
    await u.click(show);
    expect(await within(jobs).findByRole("status")).toHaveTextContent("Shown");
    await waitFor(() => expect(sent("POST", "/labels")[0]?.body).toMatchObject({ verdict: "show_anyway" }));
    // e2e-live #12: the job joins today's list at once, marked as shown at the owner's request.
    expect(await screen.findAllByText("Shown anyway")).not.toHaveLength(0);
  });

  it("How picky is a rank: the dial says about N a day and saves pick_k only, never a threshold", async () => {
    await at("#/jobs");
    await openFilters();
    const u = userEvent.setup();
    const slider = await screen.findByRole("slider", { name: /How picky/ });
    await waitFor(() => expect(slider).not.toHaveAttribute("aria-disabled")); // the inbox is in
    // The default k is 60 a month: about 2 a day, with the api's calibrated bar read-only beside it.
    expect(slider).toHaveAttribute("aria-valuetext", "about 2 a day");
    expect(screen.getByTestId("picky-bar")).toHaveTextContent(/bar 0\.\d\d: your top 60 this month/);
    slider.focus();
    await u.keyboard("{Home}"); // all the way to Broad: the most jobs
    await waitFor(() => expect(sent("PATCH", "/profile").some((c) => (c.body as { pick_k?: number }).pick_k === 500)).toBe(true));
    expect(sent("PATCH", "/profile").every((c) => !("threshold" in (c.body as object)))).toBe(true);
  });

  it("a manual bar (pick_k -1) says so, and Use automatic PATCHes pick_k 60", async () => {
    await at("#/jobs", async (s) => { const get = s.getProfile.bind(s); s.getProfile = async () => ({ ...(await get()), pick_k: -1 }); });
    await openFilters();
    const bar = await screen.findByTestId("picky-bar");
    expect(bar).toHaveTextContent(/Manual bar 0\.\d\d/);
    expect(screen.getByRole("slider", { name: /How picky/ })).toHaveAttribute("aria-disabled", "true");
    await userEvent.setup().click(within(bar).getByRole("button", { name: "Use automatic" }));
    await waitFor(() => expect(sent("PATCH", "/profile").map((c) => c.body)).toContainEqual({ pick_k: 60 }));
  });

  it("F5: after a dial is released the inbox and Why follow the saved weights, even when the api's inbox is stale", async () => {
    await at("#/jobs", async (s) => {
      const frozen = await s.inbox();
      s.inbox = async () => JSON.parse(JSON.stringify(frozen)); // an api that has not re-scored yet
    });
    const u = userEvent.setup();
    // jsdom has no layout: give the radar a box so it draws its handles.
    const cw = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "clientWidth"), ch = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "clientHeight");
    Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, get: () => 900 });
    Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get: () => 700 });
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    const text = () => rows().map((r) => r.textContent).join("|");
    const before = text();
    await u.click(within(stage()).getByRole("tab", { name: "Steer" }));
    const startup = await within(stage()).findByRole("slider", { name: /Startup/ });
    startup.focus();
    await u.keyboard("{End}");
    fireEvent.keyUp(startup, { key: "End" });
    await waitFor(() => expect(sent("PATCH", "/profile").some((c) => (c.body as { weights?: Record<string, number> }).weights?.startup === 0.5)).toBe(true));
    await new Promise((r) => setTimeout(r, 400));
    expect(text()).not.toBe(before);
    // jsdom defines these on Element.prototype, so there is usually nothing to put back: remove the override.
    if (cw) Object.defineProperty(HTMLElement.prototype, "clientWidth", cw); else delete (HTMLElement.prototype as { clientWidth?: number }).clientWidth;
    if (ch) Object.defineProperty(HTMLElement.prototype, "clientHeight", ch); else delete (HTMLElement.prototype as { clientHeight?: number }).clientHeight;
  });

  it("links Add a job to the one-box capture page", async () => {
    await at("#/jobs");
    expect(await screen.findByRole("link", { name: "Add a job" })).toHaveAttribute("href", "#/capture");
  });
});

describe("Profile: gap answers (cover v5)", () => {
  it("lists the owner's answers and deletes one, then all", async () => {
    await at("#/profile", async (s) => {
      await s.putGapAnswer({ text: "Ran the on-call rota", requirement: "On-call" });
      await s.putGapAnswer({ text: "JLPT N2", requirement: "Japanese" });
    });
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: /^Your answers/ }));
    const box = await screen.findByRole("region", { name: "Your answers" });
    expect(await within(box).findByText("Ran the on-call rota")).toBeInTheDocument();
    await u.click(within(box).getByRole("button", { name: "Delete answer: Ran the on-call rota" }));
    await waitFor(() => expect(within(box).queryByText("Ran the on-call rota")).toBeNull());
    expect(sent("DELETE", "/profile/evidence").length).toBe(1);
    await u.click(within(box).getByRole("button", { name: "Delete all answers" }));
    expect(await within(box).findByText("No answers yet.")).toBeInTheDocument();
  });
});

describe("Tailor editor", () => {
  const [id, t] = Object.entries(SAMPLE_TAILORINGS).find(([, x]) => x.status === "ready" && x.bullets.some((b) => b.ladder.some((l) => !l.guard.ok || !l.guard.claim_ok)))!;

  it("Tailor v4: the header says the impact; only meaningful rewrites get controls, as a diff in place; Keep and Undo; Export PDF is the only render", async () => {
    localStorage.clear();
    await at(`#/tailor/${id}`);
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    expect(await within(stage).findByRole("button", { name: "Tailor CV" })).toHaveAttribute("aria-pressed", "true");
    await within(stage).findByRole("button", { name: /^Download tailored CV \(PDF\)/ });
    const sheet = within(stage).getByRole("region", { name: "Your CV, as it reads now" });
    const groups = () => within(sheet).getAllByRole("group", { name: /^Bullet \d+$/ });
    expect(groups()).toHaveLength(t.bullets.length);
    // The header is the impact: requirements covered now, and with the suggested changes. One score scale.
    const now = within(stage).getByRole("status");
    expect(now).toHaveTextContent(/^Covers \d+ of \d+ things this job asks for( → \d+ of \d+ with these changes)?$/);
    expect(within(stage).getByLabelText(/^Match \d+ to \d+ out of 100$/)).toBeInTheDocument();
    expect(within(stage).queryByText(/Step \d of 5|bar 0\.|Me ↔ Job/)).toBeNull();
    // Nothing renders by itself: the PDF is export only.
    const tailorCalls = () => log.filter((c) => c.path.includes("/tailor")).length;
    const before = tailorCalls();
    // Only a bullet with a meaningful rewrite has controls; the rest show plain.
    const rows = [...sheet.querySelectorAll<HTMLElement>(".tv3-row[data-bid]")];
    const open = rows.filter((r) => r.dataset.state === "open");
    expect(open.length).toBeGreaterThan(0);
    for (const r of rows.filter((x) => x.dataset.state === "plain")) expect(within(r).queryByRole("button", { name: /^(Keep|Drop|Undo) bullet/ })).toBeNull();
    const row = open[0]!;
    const n = Number(row.getAttribute("aria-label")!.replace("Bullet ", ""));
    const bid = row.dataset.bid!;
    // The suggestion is a word diff in place with a tag naming the requirement; no highlight on unchanged words.
    expect(row.querySelector("ins")).not.toBeNull();
    expect(row.querySelector(".tv3-why")!.textContent).toMatch(/^→ \S/);
    expect(sheet.querySelectorAll("mark").length).toBe(0);
    expect(tailorCalls()).toBe(before);
    // Keep one row; the choice survives closing the editor and the header counts it.
    await u.click(within(row).getByRole("button", { name: `Keep bullet ${n}` }));
    expect(within(row).getByText("Kept")).toBeInTheDocument();
    expect(Object.keys(JSON.parse(localStorage.getItem(`wl.tailor.v2.${id}`)!).choice)).toEqual([bid]);
    await u.click(within(row).getByRole("button", { name: `Undo bullet ${n}` }));
    expect(within(row).getByRole("button", { name: `Keep bullet ${n}` })).toBeInTheDocument();
    await u.click(within(row).getByRole("button", { name: `Keep bullet ${n}` }));
    const ok = JSON.parse(localStorage.getItem(`wl.tailor.v2.${id}`)!).choice[bid] as number;
    expect(ok).toBeGreaterThan(0);
    // A refusal, when shown, is one plain grey line (no red box).
    expect(sheet.querySelector(".tv3-ghost")).toBeNull();
    await u.click(within(stage).getByRole("button", { name: /^Download tailored CV \(PDF\)/ }));
    await waitFor(() => expect(sent("POST", `/tailorings/${id}/render`).at(-1)?.body).toEqual({ choices: { [bid]: ok } }));
    expect(await within(stage).findByLabelText("Render result")).toHaveTextContent(/^1 page/);
    expect(within(stage).getByRole("link", { name: "Download .tex" })).toHaveAttribute("download", "cv-tailored.tex");
    // A requirement meter (folded on a narrow stage) lights the bullets that speak to it.
    await u.click(within(stage).getByRole("button", { name: /^What the job asks for/ }));
    const meters = within(stage).getByRole("complementary", { name: "What the job asks for" });
    const meter = meters.querySelector<HTMLButtonElement>(".tv2-meter")!;
    await u.click(meter);
    expect(meter).toHaveAttribute("aria-pressed", "true");
    await u.click(within(stage).getByRole("button", { name: "Mark applied" }));
    await waitFor(() => expect(sent("POST", `/applications/${id}`).at(-1)?.body).toEqual({ state: "applied" }));
    expect(await within(stage).findByText("Applied")).toBeInTheDocument();
    expect(log.filter((c) => c.path.includes("/tailor") && c.m !== "GET" && !c.path.endsWith("/render"))).toHaveLength(0);
  });

  it("Tailor v4: source bullet under the tag; Keep all (n) keeps guard-passed edits and undoes; skim is a toggle; J/K order does not change as rows are kept", async () => {
    localStorage.clear();
    await at(`#/tailor/${id}`);
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await within(stage).findByRole("button", { name: /^Download tailored CV \(PDF\)/ });
    const sheet = within(stage).getByRole("region", { name: "Your CV, as it reads now" });
    const open = [...sheet.querySelectorAll<HTMLElement>('.tv3-row[data-state="open"]')];
    expect(open.length).toBeGreaterThan(0);
    expect(open[0]!.querySelector(".tv3-src")!.textContent).toMatch(/^From your CV: “/);
    expect(within(stage).getByText(/^Counts only requirements a line of your CV supports/)).toBeInTheDocument();
    // The skim is off until asked for.
    expect(within(stage).queryByRole("region", { name: "Recruiter skim" })).toBeNull();
    await u.click(within(stage).getByRole("button", { name: "Recruiter skim" }));
    expect(within(stage).getByRole("region", { name: "Recruiter skim" })).toHaveTextContent(/found before, \d+ with your changes/);
    // J/K walk a fixed order: after Y the next J lands on the row after it, not the same index again.
    const bids = () => [...sheet.querySelectorAll<HTMLElement>(".tv3-row[data-cur]")].map((r) => r.dataset.bid);
    await u.keyboard("j"); const first = bids()[0];
    await u.keyboard("y"); await u.keyboard("k"); expect(bids()[0]).toBe(first);
    // Keep all keeps what is left; Undo puts the choices back as they were.
    const n = sheet.querySelectorAll('.tv3-row[data-state="open"]').length;
    await u.click(within(stage).getByRole("button", { name: `Keep all (${n})` }));
    expect(sheet.querySelectorAll('.tv3-row[data-state="open"]')).toHaveLength(0);
    await u.click(within(stage).getByRole("button", { name: "↺ Undo keep all" }));
    expect(sheet.querySelectorAll('.tv3-row[data-state="open"]')).toHaveLength(n);
  });

  it("Tailor v4: a chip steers the best bullet with evidence, then the next; one outcome per press; the draft shows before its claim check; no evidence asks the gap question", async () => {
    localStorage.clear();
    const FICTION = "Fluent Mandarin negotiation with zoological suppliers";
    const reqs = ["Kubernetes in production", "Webhook delivery retries", "MSc degree in a STEM field", "Confident in Rust and Terraform", FICTION];
    const targets = (k: number) => steerTargets(t.bullets.map((b) => ({ id: b.bullet_id, text: b.original, cos: 0.3 })), reqs[k]!);
    const k = reqs.findIndex((_, i) => targets(i).length > 0);
    expect(k).toBeGreaterThanOrEqual(0);
    const asked: string[] = [];
    let claimFails = false;
    let hold: Promise<void> = Promise.resolve();
    const seen = new Map<string, number>();
    await at(`#/tailor/${id}`, async (s) => {
      const get = s.tailoring.bind(s);
      // Cosines under the floor everywhere, so shared terms decide which chips have evidence.
      s.tailoring = async (x) => { const r = await get(x); return x !== id ? r : { ...r, requirements: reqs,
        bullets: r.bullets.map((b) => ({ ...b, ladder: b.ladder.map((l, i) => (i ? l : { ...l, cover: reqs.map(() => 0.3) })) })) }; };
      s.steer = async (_e, bid, r, mode) => {
        const key = `${bid}:${r}`;
        const n = (seen.get(key) ?? 0) + 1;
        seen.set(key, n);
        asked.push(`${key}:${n === 1 ? "draft" : "check"}`);
        await hold;
        if (n === 1) return { text: "x", draft: "Steered wording, same facts.", mode, provider: "cerebras", pending: true, guard: { ok: true, claim_ok: null, reasons: [] } };
        seen.delete(key);
        return claimFails
          ? { text: "x", draft: "Steered wording, same facts.", mode, provider: "cerebras", guard: { ok: false, claim_ok: false, unsupported: ["same facts"], reasons: ["claim_check"] } }
          : { text: "x", draft: "Steered wording, same facts.", mode, provider: "cerebras", guard: { ok: true, claim_ok: true, reasons: [] } };
      };
    });
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await within(stage).findByRole("button", { name: /^Download tailored CV \(PDF\)/ });
    const sheet = within(stage).getByRole("region", { name: "Your CV, as it reads now" });
    const chips = () => within(stage).getByRole("list", { name: "What the job asks for" }).querySelectorAll<HTMLButtonElement>("button");
    // A requirement no bullet carries evidence for: said at once, the gap question offered, no model call.
    await u.click(chips()[reqs.length - 1]!);
    expect(within(stage).getByText(/Your CV has nothing on “Fluent Mandarin.*” yet/)).toBeInTheDocument();
    expect(within(stage).getByRole("button", { name: /^Answer: Have you done fluent Mandarin/ })).toBeInTheDocument();
    expect(asked).toEqual([]);
    // A background ask is an info chip read against the CV; a skill no bullet names says so; neither calls the model.
    await u.click(chips()[2]!);
    expect(within(stage).getByText(/A background ask: no bullet is rewritten for it/)).toBeInTheDocument();
    expect(chips()[2]!.dataset.kind).toBe("background");
    await u.click(chips()[3]!);
    expect(within(stage).getByText(/Your CV has nothing on Rust, Terraform yet/)).toBeInTheDocument();
    expect(within(stage).queryByText(/A background ask/)).toBeNull();
    expect(asked).toEqual([]);
    // The draft shows once the local guard passes; Keep waits for the claim check (the same call, made again).
    let open = () => {};
    hold = new Promise((r) => { open = r; });
    await u.click(chips()[k]!);
    expect(within(stage).queryByText(/Your CV has nothing on/)).toBeNull();
    const first = open;
    hold = new Promise((r) => { open = r; });
    await act(async () => { first(); });
    await waitFor(() => expect(sheet.querySelectorAll(".tv3-row ins").length).toBeGreaterThan(0));
    const row = () => [...sheet.querySelectorAll<HTMLElement>(".tv3-row")].find((r) => r.textContent!.includes("Steered wording"))!;
    expect(within(row()).getByRole("button", { name: /^Keep bullet/ })).toBeDisabled();
    await act(async () => { open(); });
    await waitFor(() => expect(within(row()).getByRole("button", { name: /^Keep bullet/ })).toBeEnabled());
    // The best bullet cleared, so the next one was never asked.
    const ids = targets(k).slice(0, 1);
    expect(asked.sort()).toEqual(ids.flatMap((b) => [`${b}:${k}:check`, `${b}:${k}:draft`]).sort());
    expect(sheet.querySelectorAll(".tv3-row ins").length).toBeGreaterThan(0);
    // Esc puts every bullet back as it was.
    await u.keyboard("{Escape}");
    await waitFor(() => expect(sheet.textContent).not.toContain("Steered wording"));
    // One ask per bullet: pressing the chip off and on while its draft is still being written starts nothing new.
    asked.length = 0;
    claimFails = true;
    hold = new Promise((r) => { open = r; });
    const k2 = reqs.findIndex((_, i) => i !== k && targets(i).length > 0);
    expect(k2).toBeGreaterThanOrEqual(0);
    await u.click(chips()[k2]!); await u.click(chips()[k2]!); await u.click(chips()[k2]!);
    await act(async () => { open(); });
    // A claim check that fails on every bullet tried puts them back and ends in one line, with no notes on the sheet.
    expect(await within(stage).findAllByText(/^Not rewritten toward “.*”: the claim check could not back "same facts"/)).toHaveLength(1);
    expect(sheet.textContent).not.toContain("Steered wording");
    expect(sheet.textContent).not.toContain("Not used:");
    expect(asked.filter((x) => x.endsWith(":draft"))).toHaveLength(targets(k2).length);
    // Keep on a cleared draft keeps it as a live draft (-1); it comes back from the cache, with no new call.
    claimFails = false;
    const before = asked.length;
    await u.click(chips()[k]!);
    await waitFor(() => expect(sheet.textContent).toContain("Steered wording"));
    expect(asked).toHaveLength(before);
    await u.click(within(row()).getByRole("button", { name: /^Keep bullet/ }));
    expect(Object.values(JSON.parse(localStorage.getItem(`wl.tailor.v2.${id}`)!).choice)).toContain(-1);
  });

  it("Tailor v5: evidence in a CV bullet the tailoring left out is offered in one line; Add it takes it in, steered, with Keep", async () => {
    localStorage.clear();
    let left = "", word = "", adopted = false;
    const asked: string[] = [];
    await at(`#/tailor/${id}`, async (s) => {
      const get = s.tailoring.bind(s);
      s.tailoring = async (x) => {
        const r = await get(x);
        if (x !== id) return r;
        const [keep, out] = r.bullets;
        left = out!.bullet_id;
        // A word only the left-out bullet has: the chip's evidence sits outside the tailoring.
        word = out!.original.split(/\s+/).find((w) => w.length > 5 && !keep!.original.toLowerCase().includes(w.toLowerCase()))!.replace(/[^\w]/g, "");
        const base = { ...keep!, ladder: keep!.ladder.map((l, i) => (i ? l : { ...l, cover: [0.3] })) };
        return { ...r, requirements: [`Hands-on ${word} ownership`], bullets: adopted ? [base, { ...out!, ladder: [{ ...out!.ladder[0]!, cover: [0.6] }] }] : [base] };
      };
      s.steer = async (_e, bid, r, mode) => {
        asked.push(`${bid}:${r}:${mode}`);
        adopted = true;
        return { text: "Taken in, steered.", draft: "Taken in, steered.", mode, provider: "cerebras", guard: { ok: true, claim_ok: true, reasons: [] } };
      };
    });
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await within(stage).findByRole("button", { name: /^Download tailored CV \(PDF\)/ });
    const chips = within(stage).getByRole("list", { name: "What the job asks for" }).querySelectorAll<HTMLButtonElement>("button");
    await u.click(chips[0]!);
    // Not "nothing on": the whole CV is read, and the bullet holding the evidence is offered.
    expect(within(stage).queryByText(/Your CV has nothing on/)).toBeNull();
    expect(stage.querySelector(".tv3-offer")?.textContent).toMatch(/^ⓘ Your \w+ bullet “.+” covers .+: add it\?/);
    expect(asked).toEqual([]);
    await u.click(within(stage).getByRole("button", { name: /^Add your .* bullet, rewritten toward/ }));
    const sheet = within(stage).getByRole("region", { name: "Your CV, as it reads now" });
    await waitFor(() => expect(sheet.textContent).toContain("Taken in, steered."));
    expect(asked[0]).toBe(`${left}:0:steer`);
    const row = [...sheet.querySelectorAll<HTMLElement>(".tv3-row")].find((r) => r.textContent!.includes("Taken in"))!;
    await u.click(within(row).getByRole("button", { name: /^Keep bullet/ }));
    expect(JSON.parse(localStorage.getItem(`wl.tailor.v2.${id}`)!).choice[left]).toBe(-1);
  });

  it("Tailor v2 live row: Aim at / Shorter go to /steer; Accept waits for both checks; an accepted draft prints as -1", async () => {
    localStorage.clear();
    const b0 = t.bullets[0]!;
    const asked: string[] = [];
    let next: "blocked" | "ok" | "spent" = "blocked";
    await at(`#/tailor/${id}`, async (s) => {
      s.steer = async (_e, bid, _r, mode) => {
        asked.push(`${bid}:${mode}`);
        if (next === "spent") throw new ApiRequestError(429, "fast_spent", "spent");
        const blocked = next === "blocked";
        return { text: b0.original, draft: blocked ? "Ran Kubernetes everywhere." : "Shorter, same facts.", mode, provider: "cerebras",
          guard: { ok: !blocked, claim_ok: blocked ? null : true, new_tokens: blocked ? ["kubernetes"] : [], reasons: blocked ? ["new_tokens"] : [] } };
      };
    });
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await within(stage).findByRole("button", { name: /^Download tailored CV \(PDF\)/ });
    const sheet = within(stage).getByRole("region", { name: "Your CV, as it reads now" });
    const row = within(sheet).getByRole("group", { name: "Bullet 1" });
    await u.click(await within(row).findByRole("button", { name: "Shorten bullet 1" }));
    expect(await within(row).findByText(/^Not offered: adds kubernetes/)).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: "Accept live draft for bullet 1" })).toBeDisabled();
    next = "ok";
    await u.click(within(row).getByRole("button", { name: "Shorten bullet 1" }));
    expect(await within(row).findByText(/^Checked: no new facts/)).toBeInTheDocument();
    await u.click(within(row).getByRole("button", { name: "Accept live draft for bullet 1" }));
    expect(within(row).getByText("Kept (fast draft)")).toBeInTheDocument();
    expect(row.querySelector(".tv3-b")).toHaveTextContent("Shorter, same facts.");
    expect(asked).toEqual([`${b0.bullet_id}:shorten`, `${b0.bullet_id}:shorten`]);
    await u.click(within(stage).getByRole("button", { name: /^Download tailored CV \(PDF\)/ }));
    await waitFor(() => expect(sent("POST", `/tailorings/${id}/render`).at(-1)?.body).toEqual({ choices: { [b0.bullet_id]: -1 } }));
    // A spent share says so plainly and points at the written versions.
    next = "spent";
    const row2 = within(sheet).getByRole("group", { name: "Bullet 2" });
    await u.click(within(row2).getByRole("button", { name: "Shorten bullet 2" }));
    expect(await within(row2).findByText(/fast model's share is spent for today\. The written versions \(Gemini\) still work/)).toBeInTheDocument();
  });

  it("Tailor v3: while the ladder is written the paper shows at once and each bullet's state fills beside it", async () => {
    await at(`#/tailor/${id}`, async (s) => {
      const get = s.tailoring.bind(s);
      s.tailoring = async (x) => {
        const r = await get(x);
        return x !== id ? r : { ...r, status: "pending", progress: { stage: "writing", done: 1, total: r.bullets.length, written: [r.bullets[0]!.bullet_id] },
          bullets: r.bullets.map((b) => ({ ...b, ladder: [] })) };
      };
    });
    const stage = await screen.findByRole("region", { name: "Job stage" });
    expect(await within(stage).findByText(`Writing ${t.bullets.length} bullets · 1 written`)).toBeInTheDocument();
    expect(within(stage).getByRole("progressbar", { name: "Tailoring progress" })).toBeInTheDocument();
    const sheet = within(stage).getByRole("region", { name: "Your CV, as it reads now" });
    expect(within(sheet).getAllByRole("group", { name: /^Bullet \d+$/ })).toHaveLength(t.bullets.length);
    expect(within(sheet).getAllByText("written · checking next")).toHaveLength(1);
  });

  it("Tailor v3 sounds: every handler calls cue(), none on load, and the toggle silences them", async () => {
    localStorage.clear();
    await at(`#/tailor/${id}`, async (st) => {
      const get = st.tailoring.bind(st), r = st.render.bind(st);
      // A second wording on one rung (the variant flip), and a render that runs a line over (a limit reached).
      st.tailoring = async (x) => {
        const v = await get(x);
        if (x !== id) return v;
        return { ...v, bullets: v.bullets.map((b) => ({ ...b, ladder: b.ladder.map((l, j) => j === 0 ? l : { ...l, alternatives: [l, { ...l, text: `${l.text} in production` }] }) })) };
      };
      st.render = async (...a) => ({ ...(await r(...a)), overflow_lines: 1 });
    });
    setSoundOn(true);
    try {
      const u = userEvent.setup();
      const stage = await screen.findByRole("region", { name: "Job stage" });
      await within(stage).findByRole("button", { name: /^Download tailored CV \(PDF\)/ });
      heard.length = 0;
      expect(heard).toEqual([]);
      // Each handler, alone: the 60 ms gate is reset so every one is heard.
      const hears = async (name: string, act: () => Promise<unknown> | void) => { resetTailorSoundGate(); heard.length = 0; await act(); await waitFor(() => expect(heard).toContain(name)); };
      const sheet = within(stage).getByRole("region", { name: "Your CV, as it reads now" });
      const row = sheet.querySelector<HTMLElement>('.tv3-row[data-state="open"]')!;
      const n = Number(row.getAttribute("aria-label")!.replace("Bullet ", ""));
      await hears("variant", () => u.click(within(row).getByRole("button", { name: /^Another wording/ })));
      await hears("accept", () => u.click(within(row).getByRole("button", { name: `Keep bullet ${n}` })));
      await hears("unlock", () => u.click(within(row).getByRole("button", { name: `Undo bullet ${n}` })));
      await hears("reject", () => u.click(within(row).getByRole("button", { name: `Drop bullet ${n}, keep your wording` })));
      await hears("unlock", () => u.click(within(row).getByRole("button", { name: `Undo bullet ${n}` })));
      await hears("step", () => u.keyboard("j")); // J moves to the next suggestion
      await hears("accept", () => u.keyboard("y")); // Y keeps it
      await hears("unlock", () => u.click(within(sheet).getAllByRole("button", { name: /^Undo bullet/ })[0]!));
      await hears("sector", () => u.click(within(stage).getByRole("button", { name: /^What the job asks for/ })));
      const meter = within(stage).getByRole("complementary", { name: "What the job asks for" }).querySelector<HTMLButtonElement>(".tv2-meter")!;
      await hears("evidence", () => u.click(meter));
      await u.click(within(row).getByRole("button", { name: `Keep bullet ${n}` }));
      await hears("limit", () => u.click(within(stage).getByRole("button", { name: /^Download tailored CV \(PDF\)/ })));
      // The header toggle off: the same handler is silent.
      setSoundOn(false);
      resetTailorSoundGate(); heard.length = 0;
      await u.click(meter);
      expect(heard).toEqual([]);
    } finally { setSoundOn(false); }
  });

  it("Tailor v3 sounds: a rewrite landing while the ladder is written ticks once, not on load", async () => {
    let done = 1;
    await at(`#/tailor/${id}`, async (s) => {
      const get = s.tailoring.bind(s);
      s.tailoring = async (x) => {
        const r = await get(x);
        return x !== id ? r : { ...r, status: "pending", progress: { stage: "writing", done: done++, total: r.bullets.length, written: [] }, bullets: r.bullets.map((b) => ({ ...b, ladder: [] })) };
      };
    });
    setSoundOn(true);
    try {
      resetTailorSoundGate(); heard.length = 0;
      const stage = await screen.findByRole("region", { name: "Job stage" });
      await within(stage).findByText(`Writing ${t.bullets.length} bullets · 1 written`);
      expect(heard).not.toContain("landed");
      await within(stage).findByText(`Writing ${t.bullets.length} bullets · 2 written`, undefined, { timeout: 5000 });
      await waitFor(() => expect(heard).toContain("landed"));
    } finally { setSoundOn(false); }
  }, 10000);

  it("Export PDF renders once on press and offers the download; nothing draws a PDF on the stage", async () => {
    await at(`#/tailor/${id}`, async (st) => {
      const r = st.render.bind(st);
      st.render = async (...a) => ({ ...(await r(...a)), pdf_url: "https://storage.example/signed.pdf" });
    });
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    const exp = await within(stage).findByRole("button", { name: /^Download tailored CV \(PDF\)/ });
    expect(exp).toBeDisabled();
    expect(sent("POST", `/tailorings/${id}/render`)).toHaveLength(0);
    await u.click(within(stage).getByRole("button", { name: /^Keep all \(\d+\)/ }));
    expect(exp).toHaveTextContent(/· [1-9]\d* kept$/);
    await u.click(exp);
    await waitFor(() => expect(sent("POST", `/tailorings/${id}/render`)).toHaveLength(1));
    expect(await within(stage).findByRole("link", { name: "Download PDF" })).toHaveAttribute("href", "https://storage.example/signed.pdf");
    expect(within(stage).queryByTitle(/^Tailored CV for/)).toBeNull();
  });
});

describe("Search, sweep and market", () => {
  it("repeats a search from the cache with no loader, then slides in the jobs that arrived (JR-66)", async () => {
    const hit = (id: string, score: number) => ({ event_id: id, title: `Role ${id}`, company: { id: "c", name: "Acme" }, url: "https://x", published_at: new Date().toISOString(), score, bar: 0.5, gap: score - 0.5, outcome: "above_bar", posted: "recent" });
    let calls = 0;
    await at("#/search");
    await screen.findByRole("table", { name: /Search results/ });
    server.use(http.post(`${API}/search`, async () => {
      calls++;
      return HttpResponse.json({ results: calls === 1 ? [hit("a", 0.8)] : [hit("b", 0.9), hit("a", 0.8)], older: [], days: 30, bar: 0.5, hidden: 0 });
    }));
    clearCached();
    const u = userEvent.setup();
    await u.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(screen.getAllByText("Role a").length).toBeGreaterThan(0));
    await u.click(screen.getByRole("button", { name: "Search" }));
    expect(screen.queryByRole("status", { name: "Search progress" })).toBeNull();
    expect(screen.getAllByText("Role a").length).toBeGreaterThan(0);
    expect(await screen.findByTestId("new-since")).toHaveTextContent(/1 new since \d\d:\d\d/);
    expect(screen.getAllByText("Role b").length).toBeGreaterThan(0);
  });

  it("shows progress while a search is out, then a plain error with Retry (JR-56)", async () => {
    let release: () => void = () => {};
    let fail = true;
    await at("#/search");
    await screen.findByRole("table", { name: /Search results/ });
    clearCached(); // a true cold search: a repeat of the same question is served from the cache (JR-66)
    server.use(http.post(`${API}/search`, async () => {
      await new Promise<void>((r) => { release = r; });
      return fail ? HttpResponse.json({ error: "boom" }, { status: 500 }) : HttpResponse.json({ results: [], older: [], days: 30, bar: 0.5, hidden: 0 });
    }));
    await userEvent.setup().click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByRole("status", { name: "Search progress" })).toHaveTextContent(/embedding your query/);
    expect(screen.getByLabelText("Search readings")).toBeInTheDocument();
    release();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/Couldn't search/);
    fail = false;
    await userEvent.setup().click(within(alert).getByRole("button", { name: "Retry" }));
    release();
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });
  it("coverage: a search naming a company no source covers finds its board, says what it holds, and Show anyway lists it", async () => {
    resetCoverage();
    await at("#/search");
    const u = userEvent.setup();
    await screen.findByRole("table", { name: /Search results/ });
    const q = screen.getByLabelText("What are you looking for?");
    await u.clear(q);
    await u.type(q, "ai engineer brindlewood{Enter}");
    await waitFor(() => expect(sent("POST", "/discover").map((c) => c.body)).toContainEqual({ q: "ai engineer brindlewood" }));
    const line = await screen.findByTestId("coverage-line", undefined, { timeout: 6000 });
    await waitFor(() => expect(line).toHaveTextContent(/^New sourceBrindlewood: 3 roles · 0 match your rules · Show anyway$/), { timeout: 6000 });
    await u.click(within(line).getByRole("button", { name: "Show anyway" }));
    expect(screen.getByRole("radio", { name: "Everything" })).toBeChecked();
    const table = screen.getByRole("table", { name: /Search results/ });
    await waitFor(() => expect(within(table).getAllByText(/Brindlewood/).length).toBe(3));
    expect(within(line).queryByRole("button", { name: "Show anyway" })).toBeNull();
    // The same search again does not look again.
    await u.click(screen.getByRole("radio", { name: "Your rules" }));
    expect(sent("POST", "/discover").filter((c) => (c.body as { q?: string }).q === "ai engineer brindlewood")).toHaveLength(1);
    // Typing searched as it went (live search); no half-typed query was looked up.
    expect(sent("POST", "/discover").map((c) => (c.body as { q?: string }).q).filter((q) => q !== "ai engineer brindlewood" && q !== "ML platform engineer")).toEqual([]);
  });

  it("searches recent jobs exactly, including ones that never reached me, and watches a company", async () => {
    await at("#/search");
    const u = userEvent.setup();
    const table = await screen.findByRole("table", { name: /Search results/ });
    // Your hard rules apply by default (JR-44): removed jobs are counted, not listed, until "Show all".
    // The table can render from the search cache (an earlier test asked the same question) before the request that
    // revalidates it reaches the log, so wait for the request rather than read it at once.
    await waitFor(() => expect(sent("POST", "/search")[0]?.body).toMatchObject({ text: "ML platform engineer", days: 30, all: false }));
    // Plain words: matches, and what the rules hid with a way to see it (search v3).
    expect(await screen.findByText(/\d+ matching jobs? hidden by your rules/)).toBeInTheDocument();
    expect(screen.getByText(/\d+ matching jobs? hidden by your rules/).closest("p")).toHaveTextContent(/^\d+ match(es)? · 30 days · \d+ matching jobs? hidden by your rules \(show them\)/);
    expect(within(table).queryAllByText(/^Removed: too senior$/)).toHaveLength(0);
    // "show" beside the hidden count is Everything.
    await userEvent.setup().click(screen.getByRole("button", { name: /^Show the \d+ jobs your rules hid$/ }));
    expect(screen.getByRole("radio", { name: "Everything" })).toBeChecked();
    await waitFor(() => expect(within(screen.getByRole("table", { name: /Search results/ })).getAllByText(/^Removed: too senior$/).length).toBeGreaterThan(0));
    // What happened says it in words; the number is the 0 to 100 match, 60 being the bar.
    expect(within(table).queryAllByText(/under bar/)).toHaveLength(0);
    expect(within(table).getAllByText(/^(Well above your bar|Clears your bar|Just below your bar|Below your bar)$/).length).toBeGreaterThan(0);
    for (const c of within(table).getAllByRole("row").slice(1).map((r) => r.querySelector("td")!.textContent!)) expect(c).toMatch(/^\d{1,3}$/);
    const q = screen.getByLabelText("What are you looking for?");
    await u.clear(q);
    await u.type(q, "Kubernetes{Enter}");
    await waitFor(() => expect(sent("POST", "/search").map((c) => c.body)).toContainEqual(expect.objectContaining({ text: "Kubernetes" })));
    await u.click(within(table).getByRole("button", { name: "Staff Platform Engineer" }));
    const det = screen.getByRole("region", { name: "Result" });
    expect(within(det).getByText("Removed: too senior")).toBeInTheDocument();
    await u.click(within(det).getByRole("button", { name: "Watch Halden Systems" }));
    await waitFor(() => expect(sent("POST", "/companies/halden-systems/watch")).toHaveLength(1));
    expect(await within(det).findByText(/Watching Halden Systems: its job board/)).toBeInTheDocument();
    // "Watch this" saves the search itself as a Subscription.
    await u.click(screen.getByRole("button", { name: "Watch this" }));
    await waitFor(() => expect(sent("POST", "/subscriptions")[0]?.body).toMatchObject({ text: "Kubernetes", radar: "job" }));
    // No threshold: that would make the watch's bar manual; the api calibrates it.
    expect(sent("POST", "/subscriptions")[0].body).not.toHaveProperty("threshold");
    expect(await screen.findByText(/Watching "Kubernetes"/)).toBeInTheDocument();
  });

  it("follows the typing: one search per pause, the last results kept on screen, and what the api read", async () => {
    await at("#/search", async (s) => {
      const search = s.search.bind(s);
      // As the api: a misspelt word comes back corrected, with the company it filtered to.
      s.search = async (b) => {
        const r = await search(b);
        return /engeineer/.test(b.text) ? { ...r, read: { text: "ai engineer", shown: "ai engineer", company: "Halden Systems" } } : r;
      };
    });
    await screen.findByRole("table", { name: /Search results/ });
    const bodies = () => sent("POST", "/search").map((c) => c.body as { text: string });
    // The table can render from the cache before the start-up search reaches the request log: wait for that request,
    // or it lands inside the fake-timer window and reads as a keystroke's.
    await waitFor(() => expect(bodies().some((b) => b.text === "ML platform engineer")).toBe(true));
    const before = bodies().length;
    const q = screen.getByLabelText("What are you looking for?");
    // Fake timers, stepped by hand: every key lands with no time passing, so the pause is exactly TYPE_PAUSE_MS
    // and the count does not depend on how fast the machine types (a loaded full run stretched real gaps).
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      const word = "halden ai engeineer";
      for (let n = 0; n <= word.length; n++) fireEvent.change(q, { target: { value: word.slice(0, n) } });
      // The old results stay while typing: no loader in between, and no request before the pause ends.
      expect(screen.getByRole("table", { name: /Search results/ })).toBeInTheDocument();
      await act(async () => { await vi.advanceTimersByTimeAsync(TYPE_PAUSE_MS - 1); });
      expect(bodies()).toHaveLength(before);
      // The pause ends: one request for the whole burst of keys (the mock answers after 200 ms).
      await act(async () => { await vi.advanceTimersByTimeAsync(1); });
      await act(async () => { await vi.advanceTimersByTimeAsync(1000); });
      expect(bodies().slice(before).map((b) => b.text)).toEqual(["halden ai engeineer"]);
      expect(screen.getByTestId("searching-for")).toHaveTextContent("Searching for: ai engineer · at Halden Systems");
    } finally {
      vi.useRealTimers();
    }
    expect(screen.getByRole("radio", { name: "Best match" })).toBeChecked();
  });

  it("lights the level the query named, folds other roles below, and says why a row leads", async () => {
    expect(litRoles(["graduate", "junior"], { read: { role_type: "internship" } })).toEqual(["graduate", "junior", "internship"]);
    expect(litRoles([], { read: { role_type: "internship" } })).toEqual([]); // empty allows every type
    await at("#/search", async (s) => {
      const search = s.search.bind(s);
      s.search = async (b) => {
        const r = await search(b);
        // As the api: the role read is a guess, so the last two rows are other roles, listed after the role's jobs.
        const n = r.results.length;
        // Search v4: the role is a phrase with the synonym titles it covers, and an unstated job the chips let in
        // carries its level guess.
        return { ...r, unrelated: 2, read: { text: b.text, role_also: ["ml engineer", "machine learning engineer"],
          role_family: { name: "applied ai engineer", top: ["applied ai engineer", "ai engineer", "ml engineer"], jobs: 365 },
          emerging: [{ name: "quantum engineer", top: ["quantum engineer"], jobs: 25 }],
          chips: [{ kind: "role", value: "ai engineer", source: "inferred", applied: true }] },
          results: r.results.map((h, i) => (i === 0 ? { ...h, matched: ["ai", "engineer"], level: "Likely entry level (asks 0-2 yrs)" } : i === 1 ? { ...h, title_near: true } : i >= n - 2 ? { ...h, other_role: true } : h)) } as typeof r;
      };
    });
    const table = await screen.findByRole("table", { name: /Search results/ });
    await waitFor(() => expect(screen.getByText(/2 other roles/)).toBeInTheDocument());
    expect(within(table).getAllByTestId("matched")[0]).toHaveTextContent("Title has ai, engineer");
    expect(within(table).getAllByTestId("matched")[1]).toHaveTextContent("Title means the role");
    expect(within(table).getAllByTestId("level-guess")[0]).toHaveTextContent("Likely entry level (asks 0-2 yrs)");
    // Synonyms, then the learned family's titles, each once and never the role itself.
    expect(screen.getByTestId("role-also")).toHaveTextContent("Also covers ml engineer, machine learning engineer, applied ai engineer");
    expect(screen.getByTestId("emerging")).toHaveTextContent("New rolesquantum engineer 25");
    const shown = within(table).getAllByRole("row").length - 1;
    // Other roles are not among the matches: they sit in a closed fold, and "show" opens it.
    expect(screen.queryByRole("table", { name: /Other roles/ })).toBeNull();
    expect(screen.getByRole("group", { name: "Read as" })).toHaveTextContent("role ai engineer");
    await userEvent.setup().click(screen.getByRole("button", { name: "Show the 2 other roles" }));
    const others = await screen.findByRole("table", { name: /Other roles/ });
    expect(within(others).getAllByRole("row")).toHaveLength(3);
    expect(within(others).getAllByTestId("matched")[0]).toHaveTextContent("Other role: close in meaning only");
    expect(within(table).getAllByRole("row").length - 1).toBe(shown);
    // Keeping the role as a filter is the chip's "guess, keep".
    await userEvent.setup().click(screen.getByRole("button", { name: "Keep ai engineer as a filter" }));
    await waitFor(() => expect((sent("POST", "/search").at(-1)!.body as { confirm?: string[] }).confirm).toEqual(["role"]));
  });

  // search-health-1206 problem 1: a window with no job of the query's role listed other roles and said none fit, while
  // the role's still-open older jobs sat in a closed fold (6 of 12 graduate queries; 13 older "software engineer London").
  it("opens the older fold when the window holds few of the role's jobs, and says they exist", async () => {
    await at("#/search", async (s) => {
      const search = s.search.bind(s);
      s.search = async (b) => {
        const r = await search(b);
        const old = (h: (typeof r.results)[number], i: number) => ({ ...h, posted: "old" as const, published_at: new Date(Date.now() - (40 + i) * 864e5).toISOString() });
        return { ...r, unrelated: r.results.length - 2,
          read: { text: b.text, chips: [{ kind: "role", value: "ai engineer", source: "inferred", applied: true }] },
          results: r.results.slice(2).map((h) => ({ ...h, other_role: true })),
          older: r.results.slice(0, 2).map(old) } as typeof r;
      };
    });
    const fold = await screen.findByRole("button", { name: "Older, still open (2)" });
    expect(fold).toHaveAttribute("aria-expanded", "true");
    expect(await screen.findByRole("table", { name: /Older/ })).toBeInTheDocument();
    expect(screen.getByText(/No ai engineer roles posted in this window\. 2 older ones are still open/)).toBeInTheDocument();
    await userEvent.setup().click(fold);
    expect(fold).toHaveAttribute("aria-expanded", "false"); // the owner can still close it
  });

  it("shows the query's reading and completions as it is typed, and removing a guessed place re-searches without it", async () => {
    await at("#/search", async (s) => {
      s.searchRead = async (q) => ({ read: { text: q, chips: [{ kind: "city", value: "London", source: "inferred", applied: true }] }, suggestions: ["ai engineer london", "ai engineer intern"] });
      const search = s.search.bind(s);
      s.search = async (b) => {
        const r = await search(b);
        const dropped = (b as { drop?: string[] }).drop?.includes("city");
        return { ...r, read: { text: "ai engineer", note: dropped ? undefined : "No ai engineer roles in London; showing all places",
          chips: [{ kind: "city", value: "London", source: "inferred", applied: false }] } } as typeof r;
      };
    });
    await screen.findByRole("table", { name: /Search results/ });
    fireEvent.change(screen.getByLabelText("What are you looking for?"), { target: { value: "ai engineer lon" } });
    const list = await screen.findByRole("list", { name: "Suggestions" });
    expect(list).toHaveTextContent("ai engineer london");
    await waitFor(() => expect(screen.getByTestId("searching-for")).toHaveTextContent("No ai engineer roles in London; showing all places"));
    const before = sent("POST", "/search").length;
    fireEvent.click(screen.getByRole("button", { name: "Remove London" }));
    await waitFor(() => expect(sent("POST", "/search").length).toBeGreaterThan(before));
    expect((sent("POST", "/search").at(-1)!.body as { drop?: string[] }).drop).toEqual(["city"]);
    fireEvent.click(screen.getByRole("button", { name: "ai engineer intern" }));
    await waitFor(() => expect((sent("POST", "/search").at(-1)!.body as { text: string }).text).toBe("ai engineer intern"));
  });

  it("puts the company's size and hiring chip on job rows, from one fetch", async () => {
    await at("#/search", async (s) => {
      const real = s.companySignals.bind(s);
      s.companySignals = async () => {
        const all = await real();
        for (const k of Object.keys(all)) all[k] = { ...all[k], band: "scale-up", employees: 300, growth: "up" };
        return all;
      };
    });
    const table = await screen.findByRole("table", { name: /Search results/ });
    await waitFor(() => expect(within(table).getAllByTestId("company-chip").length).toBeGreaterThan(1));
    expect(within(table).getAllByTestId("company-chip")[0]).toHaveTextContent("Scale-up ↑");
    expect(within(table).getAllByTestId("company-chip")[0].title).toMatch(/about 300 employees \(Wikidata\)/);
    expect(sent("GET", "/companies/signals")).toHaveLength(1);
  });

  it("overrides role types for one search", async () => {
    await at("#/search");
    await screen.findByRole("table", { name: /Search results/ });
    const chips = screen.getByRole("group", { name: "Role types" });
    await userEvent.setup().click(within(chips).getByRole("button", { name: "Internship" }));
    await waitFor(() => expect(sent("POST", "/search").at(-1)?.body).toMatchObject({ role_types: ["internship"] }));
    expect(sent("PATCH", "/profile")).toHaveLength(0);
    await userEvent.setup().click(screen.getByRole("button", { name: "Use my profile's role types" }));
    await waitFor(() => expect(sent("POST", "/search").at(-1)?.body).not.toHaveProperty("role_types"));
  });

  it("shows each source's sweep and checks now at most once per 5 minutes", async () => {
    await at("#/search");
    const u = userEvent.setup();
    const sweep = await screen.findByRole("region", { name: "Sweep" });
    await waitFor(() => expect(within(sweep).getAllByRole("row").length).toBeGreaterThan(2));
    expect(within(sweep).getByLabelText("Next check")).toHaveTextContent(/next in \d+:\d\d/);
    await u.click(within(sweep).getByRole("button", { name: "Check now" }));
    await waitFor(() => expect(sent("POST", "/check-now")).toHaveLength(1));
    expect(await within(sweep).findByText(/Checked\. Again in 5:00|Checked\. Again in 4:5\d/)).toBeInTheDocument();
    expect(within(sweep).getByRole("button", { name: "Check now" })).toBeDisabled();
  });

  it("shows role families with the skills your CV covers lit, and a missing one opens the editor with it named", async () => {
    await at("#/search");
    const fams = await store.marketFamilies();
    const list = await screen.findByRole("list", { name: "Role families" });
    const cards = within(list).getAllByRole("listitem").filter((li) => li.classList.contains("fam"));
    expect(cards).toHaveLength(fams.families.length);
    const f = fams.families[0];
    const card = within(list).getByRole("listitem", { name: f.name });
    expect(card).toHaveTextContent(`${f.week} this week`);
    expect(within(card).getByRole("img", { name: new RegExp(`^${f.name}: jobs posted per day over 28 days`) })).toBeInTheDocument();
    // Covered skills are plain lit chips; missing ones are links to the editor.
    const links = within(card).getAllByRole("link");
    expect(links).toHaveLength(f.skills.filter((s) => !s.covered).length);
    const miss = f.skills.find((s) => !s.covered && s.lift > 0)!;
    const link = within(card).getByRole("link", { name: new RegExp(`^${miss.skill}.*lifts ${miss.lift} jobs? over your bar`) });
    expect(link).toHaveAttribute("href", askHref(miss.skill, miss.lift, f.name));
    expect(sent("GET", "/market/families")).toHaveLength(1);
    // Switching to Skills and back costs no second fetch.
    const u = userEvent.setup();
    await u.click(screen.getByRole("tab", { name: "Skills" }));
    await u.click(screen.getByRole("tab", { name: "Families" }));
    expect(sent("GET", "/market/families")).toHaveLength(1);
    await u.click(link);
    const strip = (await screen.findByText("Name it in a bullet where you used it.")).closest("p")!;
    expect(strip).toHaveTextContent(new RegExp(`^${miss.skill}\\+${miss.lift} ${f.name} jobs? over your bar`));
  });

  it("ranks skills by companies asking, marks CV coverage, and a skill searches the jobs asking", async () => {
    await at("#/search");
    const u = userEvent.setup();
    // Families is the Market's first tab; the skill table is the second.
    await u.click(await screen.findByRole("tab", { name: "Skills" }));
    const market = await screen.findByRole("table", { name: /Skills by companies asking/ });
    const m = await store.market("seen");
    const rows = within(market).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(m.skills.length);
    expect(rows[0]).toHaveTextContent(m.skills[0].skill);
    expect(within(market).getAllByText(/^(Covered|Not covered)$/)).toHaveLength(m.skills.length);
    // A skill narrows the results to the postings asking for it (its event_ids).
    await waitFor(() => expect(screen.getByRole("table", { name: /Search results/ })).toBeInTheDocument());
    const sk = m.skills[0];
    await u.click(within(market).getByRole("button", { name: `Show the ${sk.jobs} jobs asking for ${sk.skill}` }));
    const res = await store.search({ text: "ML platform engineer", days: 7 });
    const want = res.results.filter((h) => sk.event_ids.includes(h.event_id)).length;
    await waitFor(() => expect(within(screen.getByRole("table", { name: /Search results/ })).getAllByRole("row").slice(1)).toHaveLength(want));
    await u.click(screen.getByRole("button", { name: `Show all results, not only ${sk.skill}` }));
    await u.click(screen.getByRole("radio", { name: "Kept" }));
    await waitFor(() => expect(log.some((c) => c.path.startsWith("/market") && c.path.includes("kept"))).toBe(true));
  });

  it("shows freshness from hop times, and marks the 7-day replay after the first CV upload", async () => {
    await at("#/profile", (s) => s.deleteProfile());
    const u = userEvent.setup();
    await screen.findByText("No CV yet");
    await u.upload(screen.getByLabelText("CV file (.tex)"), new File([SAMPLE_TEX], "cv.tex"));
    await screen.findByText(/Read 10 bullets/);
    location.hash = "#/jobs";
    const list = await screen.findByRole("list", { name: "Picked for you" });
    await waitFor(() => expect(within(list).getAllByText("Replayed").length).toBeGreaterThan(0));
    // A replayed job never says how fast it reached you: it wasn't a live delivery.
    expect(within(list).queryAllByText(/reached you in/)).toHaveLength(0);
  });

  it("says how fast a live delivery reached me", async () => {
    await at("#/jobs");
    const list = await screen.findByRole("list", { name: "Picked for you" });
    await waitFor(() => expect(within(list).getAllByText(/^reached you in [\d.]+ s$/).length).toBeGreaterThan(0));
  });
});

describe("Mounted panels (JR-25, JR-28)", () => {
  // Cover v2 (Spaceship's writer): the letter is shown up to the knob. Its keyboard reads it: End shows it all,
  // arrows move a word; moving back and resting writes everything past the knob again.
  const knobOf = (stage: HTMLElement) => within(stage).getByRole("button", { name: /^Drag to read the letter/ });
  // The sample writes at the real model's pace: a loaded parallel run (load average 14) took over 6 s. The wait is on
  // the Checks line, not a timer; the tests' own 20 s budgets leave room.
  const writeNote = async (stage: HTMLElement, u: ReturnType<typeof userEvent.setup>, timeout = 12000) => {
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    await waitFor(() => expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/)).toBeInTheDocument(), { timeout });
    knobOf(stage).focus();
    await u.keyboard("{End}");
    return within(stage).getByTestId("cover-text");
  };
  // Pre-writes (cover budget) are asked for behind the owner's back: not the streams these tests count.
  const coverStreams = () => log.filter((c) => c.path.startsWith("/cover/") && c.path.endsWith("/stream") && (c.body as { mode?: string } | undefined)?.mode !== "prewrite" && (c.body as { mode?: string } | undefined)?.mode !== "spokes" && (c.body as { mode?: string } | undefined)?.mode !== "variants");

  it("live-final: a spent day cap says so in three words and is not asked again", async () => {
    let asked = 0;
    await at("#/jobs");
    server.use(http.post(`${API}/cover/:id/stream`, async ({ request }) => {
      const body = (await request.json()) as { mode?: string };
      if (body.mode !== "prewrite") asked++;
      return HttpResponse.json({ code: "budget_exhausted", message: "the daily model budget is spent" }, { status: 429 });
    }));
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    const alert = await within(stage).findByRole("alert");
    expect(alert).toHaveTextContent(/^Daily limit reached/);
    within(alert).getByRole("button", { name: "About the limit" });
    // The writer retries a failed stream after 1, 2, 4 s; a day cap is not retried.
    await new Promise((r) => setTimeout(r, 3500));
    expect(asked).toBe(1);
  }, 15000);

  it("cover v3: used letters say so and are not asked again", async () => {
    let asked = 0;
    await at("#/jobs");
    server.use(http.post(`${API}/cover/:id/stream`, async ({ request }) => {
      if (((await request.json()) as { mode?: string }).mode !== "prewrite") asked++;
      return HttpResponse.json({ code: "letters", message: "today's letters are used" }, { status: 429 });
    }));
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    expect(await within(stage).findByRole("alert")).toHaveTextContent(/^Today's letters are used/);
    await new Promise((r) => setTimeout(r, 2500));
    expect(asked).toBe(1);
  }, 15000);

  it("cover v3: a pass that fails is tried twice, then the writer says so and stops asking", async () => {
    let asked = 0;
    await at("#/jobs");
    server.use(http.post(`${API}/cover/:id/stream`, async ({ request }) => {
      if (((await request.json()) as { mode?: string }).mode !== "prewrite") asked++;
      return HttpResponse.json({ code: "model_unavailable", message: "the model is unavailable" }, { status: 503 });
    }));
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    expect(await within(stage).findByText(/It tried twice/, {}, { timeout: 4000 })).toBeInTheDocument();
    // Before: 1, 2, 4, 8, 16, 16 s for ever, each try a pass that could spend calls (cover-spend).
    await new Promise((r) => setTimeout(r, 4500));
    expect(asked).toBe(2);
  }, 15000);

  it("cover v3: a rewrite is claim-checked once, after the letter settles, not in its stream", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await writeNote(stage, u);
    const checks = () => log.filter((c) => c.m === "POST" && /^\/cover\/[^/]+\/check$/.test(c.path));
    knobOf(stage).focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    await new Promise((r) => setTimeout(r, 300));
    await steerByAdPhrase("on-call");
    await waitFor(() => expect(coverStreams()).toHaveLength(2));
    // The first draft asks with no fresh flag (a stored letter would come back); nothing is checked yet.
    expect((coverStreams()[0].body as { fresh?: boolean }).fresh).toBeUndefined();
    await new Promise((r) => setTimeout(r, 1500));
    expect(checks()).toHaveLength(0);
    await waitFor(() => expect(checks()).toHaveLength(1), { timeout: 6000 });
    expect((checks()[0].body as { text: string }).text.length).toBeGreaterThan(50);
    await new Promise((r) => setTimeout(r, 500));
    expect(checks()).toHaveLength(1);
  }, 25000);

  it("cover v3 D: used letters show one card with the count, a live countdown and two ways on, never a lone knob", async () => {
    await at("#/jobs");
    server.use(http.post(`${API}/cover/:id/stream`, () => HttpResponse.json({ code: "letters", message: "all 15 of today's letters are used" }, { status: 429 })));
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    const card = await within(stage).findByRole("alert", { name: "Letters used" });
    expect(card).toHaveTextContent("15 of 15 letters used today");
    const clock = within(card).getByText(/^\d\d:\d\d:\d\d$/);
    const before = clock.textContent;
    await waitFor(() => expect(clock.textContent).not.toBe(before), { timeout: 2500 });
    await u.click(within(card).getByRole("button", { name: "Write it myself" }));
    const menu = within(stage).getByRole("dialog", { name: "Own model" });
    expect(menu).toBeVisible();
    expect(within(menu).getByRole("textbox", { name: "Paste letter" })).toBeInTheDocument();
    expect(within(card).getByRole("button", { name: "Use own model" })).toBeInTheDocument();
  }, 15000);

  it("cover v5: used letters offer a fast draft first; it takes the fast path, is marked Fast draft, and a spent share says Back at 00:00", async () => {
    await at("#/jobs");
    const bodies: { fast?: boolean; fresh?: boolean; mode?: string }[] = [];
    server.use(http.post(`${API}/cover/:id/stream`, async ({ request }) => {
      const b = (await request.json()) as { fast?: boolean; fresh?: boolean; mode?: string };
      if (b.mode) return HttpResponse.json({ code: "invalid", message: "x" }, { status: 400 });
      bodies.push(b);
      if (!b.fast) return HttpResponse.json({ code: "letters", message: "all 15 of today's letters are used" }, { status: 429 });
      return new HttpResponse('event: source\ndata: {"provider":"cerebras"}\n\nevent: chunk\ndata: {"text":"I build payment systems.","para":0}\n\n' +
        'event: done\ndata: {"text":"I build payment systems.","provider":"cerebras","fast_draft":true,"letter":{"header":[],"salutation":"Dear team,","sign_off":[],"words":4,"lint":[],"fast_draft":true}}\n\n',
        { headers: { "Content-Type": "text/event-stream" } });
    }));
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    const card = await within(stage).findByRole("alert", { name: "Letters used" });
    const actions = within(card).getAllByRole("button").map((b) => b.textContent);
    expect(actions[0]).toBe("Write a fast draft");
    await u.click(within(card).getByRole("button", { name: "Write a fast draft" }));
    expect(await within(stage).findByText("Fast draft")).toBeInTheDocument();
    expect(bodies.at(-1)).toMatchObject({ fast: true, fresh: true });
  }, 15000);

  it("cover v5: a fast draft past the fast share says Back at 00:00 with the other ways on", async () => {
    await at("#/jobs");
    server.use(http.post(`${API}/cover/:id/stream`, async ({ request }) => {
      const b = (await request.json()) as { fast?: boolean; mode?: string };
      if (b.mode) return HttpResponse.json({ code: "invalid", message: "x" }, { status: 400 });
      return b.fast ? HttpResponse.json({ code: "fast_spent", message: "the fast model's share for today is spent; back at 00:00" }, { status: 429 })
        : HttpResponse.json({ code: "letters", message: "all 15 of today's letters are used" }, { status: 429 });
    }));
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    let card = await within(stage).findByRole("alert", { name: "Letters used" });
    await u.click(within(card).getByRole("button", { name: "Write a fast draft" }));
    card = await within(stage).findByRole("alert", { name: "Letters used" });
    expect(await within(card).findByText("The fast model's share is spent too. Back at 00:00.")).toBeInTheDocument();
    expect(within(card).queryByRole("button", { name: "Write a fast draft" })).toBeNull();
    expect(within(card).getByRole("button", { name: "Write it myself" })).toBeInTheDocument();
  }, 15000);

  it("cover v3 D: under five letters left, the writer says how many", async () => {
    await at("#/jobs");
    server.use(http.post(`${API}/cover/:id/stream`, () => new HttpResponse(
      'event: chunk\ndata: {"text":"I build payment systems.","para":0}\n\nevent: done\ndata: {"text":"I build payment systems.","cap":{"left":3,"limit":15}}\n\n',
      { headers: { "Content-Type": "text/event-stream" } })));
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    expect(await within(stage).findByText("3 letters left today")).toBeInTheDocument();
  }, 15000);

  it("Spaceship parity: arrow keys only read (W is not a key); a steer writes the rest again from the playhead", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    const all = (await writeNote(stage, u)).textContent!.replace(/\s+/g, " ").trim();
    knobOf(stage).focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    await new Promise((r) => setTimeout(r, 600));
    // Before: the rest was cut and written again on rest. Now nothing is asked and nothing is lost.
    expect(coverStreams()).toHaveLength(1);
    await u.keyboard("{End}");
    expect(within(stage).getByTestId("cover-text").textContent!.replace(/\s+/g, " ").trim()).toBe(all);
    knobOf(stage).focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}w");
    // W is not a key (cover feel 3: the controls are Spaceship's). The letter here is stored, so a drag back only
    // reads it; a phrase taken from the ad steers it and writes on from the knob.
    await new Promise((r) => setTimeout(r, 300));
    expect(coverStreams()).toHaveLength(1);
    await steerByAdPhrase("on-call");
    await waitFor(() => expect(coverStreams()).toHaveLength(2));
    const words = all.split(" ");
    expect((coverStreams()[1].body as { from: string }).from.replace(/\s+/g, " ").trim()).toBe(words.slice(0, words.length - 3).join(" "));
  }, 20000);

  it("cover v3 C: Endings is a visible chip; a click on an ending in its list puts it in", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await writeNote(stage, u);
    const endings = stage.querySelector<HTMLButtonElement>('[data-chip="endings"]')!;
    await waitFor(() => expect(endings).toBeVisible());
    await u.click(endings);
    const panel = stage.querySelector<HTMLElement>(".sp-scrub")!;
    // Owner 10:40: the endings' own words, top to bottom; no "as is" tab, numbers, Take or Keep.
    await waitFor(() => expect(panel.querySelectorAll(".sp-scrub-item")).toHaveLength(4), { timeout: 3000 });
    expect(within(panel).queryByRole("button", { name: "Take" })).toBeNull();
    expect(panel).not.toHaveTextContent("as is");
    await u.click(panel.querySelectorAll<HTMLButtonElement>(".sp-scrub-item")[0]);
    knobOf(stage).focus();
    await u.keyboard("{End}");
    await waitFor(() => expect(within(stage).getByTestId("cover-text").textContent!.replace(/\s+/g, " ")).toMatch(/served features to models over gRPC at low latency\./));
  }, 20000);

  it("cover v4: no free-floating dial knobs on this surface (tone and length live under Style)", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await writeNote(stage, u);
    await u.click(within(stage).getByRole("button", { name: "Style" }));
    expect(within(stage).queryByRole("button", { name: /^Add a .* knob$/ })).toBeNull();
    expect(stage).not.toHaveTextContent(/\+Tone|\+Detail|\+Length/);
    expect(stage.querySelector('[data-chip="clear"]')).not.toBeVisible();
  }, 20000);

  it("e2e-live #10: a written note is still there when the Cover tab is opened again, with no new model call", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    const written = (await writeNote(stage, u)).textContent!.replace(/\s+/g, " ");
    expect(written).toMatch(/^The .+ matches what I have built so far/);
    expect(coverStreams()).toHaveLength(1);
    // The writer closes back to the list, then opens again.
    await u.click(within(stage).getByRole("button", { name: "Close and show the list" }));
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    const back = await within(stage).findByTestId("cover-text", {}, { timeout: 4000 });
    // A saved letter opens with all of it shown and its check said.
    await waitFor(() => expect(back.textContent!.replace(/\s+/g, " ")).toBe(written));
    expect(within(stage).getByText(/^Saved /)).toBeInTheDocument();
    expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText("1 claim to check")).toBeInTheDocument();
    // QA fixes 4: and named under the letter, as a link to it.
    expect(within(stage).getByRole("button", { name: "1 claim to check" })).toBeInTheDocument();
    expect(coverStreams()).toHaveLength(1);
  }, 20000); // the sample writes at the real model's pace, so a loaded run needs more than vitest's 5 s

  it("writes the cover note over the JR-24 stream, checked, with the dials at midway", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    const text = await writeNote(stage, u);
    // The sample note is written for this job, from this CV.
    const job = (await jobInbox()).top[0];
    expect(text.textContent!.replace(/\s+/g, " ")).toMatch(new RegExp(`^The ${job.event.title} role at ${job.event.company!.name} matches what I have built so far\\.`));
    // Cover v4 E4: one line, "1 claim to check", and the claim's words as a quiet link (its reason on hover).
    const checks = within(stage).getByRole("region", { name: "Checks" });
    expect(within(checks).getByText("1 claim to check")).toBeInTheDocument();
    const claim = within(checks).getByRole("button", { name: /kubernetes/i });
    expect(claim).toHaveAttribute("title", expect.stringMatching(/^Not in your CV or the ad: .*kubernetes/i));
    expect(checks).not.toHaveTextContent(/Sentence \d/);
    expect(coverStreams()[0]).toMatchObject({ m: "POST", body: { warmth: 0.5, technical: 0.5, length: 0.5 } });
    expect(coverStreams()[0].body).not.toHaveProperty("from");
    // Cover v2 part 2: the letter's frame (made without a model) around the body, and each paragraph's length.
    const header = within(stage).getByTestId("cover-header");
    expect(header).toHaveTextContent(`Subject: Application for ${job.event.title}`);
    expect(header).toHaveTextContent("Dear Hiring Manager,");
    expect(within(stage).getByText(/^Kind regards,/)).toBeInTheDocument();
    // Cover v4 B: no paragraph counters; the facts the letter uses, with their sources in a fold (the unsourced one is
    // never shown).
    expect(within(stage).queryByLabelText("Paragraph lengths")).toBeNull();
    expect(stage).not.toHaveTextContent(/¶\d/);
    const facts = within(stage).getByRole("region", { name: "Facts used" });
    const chip = within(facts).getAllByRole("link", { hidden: true })[0];
    expect(chip).toHaveAttribute("href", "https://example.com/engineering/feature-store");
    expect(chip).toHaveAttribute("rel", "noopener noreferrer");
  }, 15000);

  it("Spaceship: a steer with the knob moved back writes everything past it again, once, from exactly the words kept", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    const all = (await writeNote(stage, u)).textContent!.replace(/\s+/g, " ");
    expect(coverStreams()).toHaveLength(1);
    // Back five words, then a steer (a phrase from the ad): one call, the kept words as `from` (keys alone only read).
    knobOf(stage).focus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    await new Promise((r) => setTimeout(r, 300));
    expect(coverStreams()).toHaveLength(1);
    await steerByAdPhrase("on-call");
    await waitFor(() => expect(coverStreams()).toHaveLength(2));
    const words = all.trim().split(" ");
    const body = coverStreams()[1].body as { from?: string; length: number };
    expect(body.from!.replace(/\s+/g, " ").trim()).toBe(words.slice(0, words.length - 5).join(" "));
    expect(coverStreams().every((c) => !c.path.includes("?"))).toBe(true);
    await waitFor(() => expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/)).toBeInTheDocument(), { timeout: 6000 });
    await new Promise((r) => setTimeout(r, 300));
    expect(coverStreams()).toHaveLength(2);
  }, 20000);

  it("finishes the cover note under StrictMode, whose effects run twice", async () => {
    await at("#/jobs", undefined, true);
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    const text = await writeNote(stage, u, 8000);
    expect(text.textContent!.replace(/\s+/g, " ")).toMatch(/^The .+ role at [^.]+ matches what I have built so far\. In my last role/);
    // StrictMode's second mount must not mark the letter stale and cut the first pass for a second one.
    await new Promise((r) => setTimeout(r, 300));
    expect(coverStreams()).toHaveLength(1);
  }, 15000);

  it("JR-52: a cover spider release rewrites past the knob only when a tone spoke changed its dials", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    await waitFor(() => expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/)).toBeInTheDocument(), { timeout: 6000 });
    // Nothing read yet: the knob is at the start, so all of the letter is past it.
    expect(coverStreams()).toHaveLength(1);
    await u.click(within(stage).getByRole("button", { name: "Own model" }));
    await u.click(within(stage).getByRole("button", { name: "Prompt and tone" }));
    await u.click(within(stage).getByRole("button", { name: "Tone spider" }));
    const req = within(stage).getAllByRole("slider").find((el) => !["Technical", "Warm", "Concise"].includes(el.getAttribute("aria-label") ?? "") && el.getAttribute("type") !== "range")!;
    req.focus();
    await u.keyboard("{End}");
    await new Promise((r) => setTimeout(r, 300));
    expect(coverStreams()).toHaveLength(1); // requirement spokes only rewrite the hand-off instructions
    within(stage).getByRole("slider", { name: "Warm" }).focus();
    await u.keyboard("{End}");
    await waitFor(() => expect(coverStreams()).toHaveLength(2));
    expect(coverStreams()[1].body).toMatchObject({ warmth: 1, technical: 0.5, length: 0.5 });
    await u.keyboard("{End}"); // already at the end: same dials, no new stream
    await new Promise((r) => setTimeout(r, 300));
    expect(coverStreams()).toHaveLength(2);
  }, 20000);

  it("Cover v2 scrubber: the Endings chip offers checked endings for its sentence, diffed; Enter takes one in place", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    // A new draft plays itself; any key on the knob stops it, here before it has moved.
    (await within(stage).findByRole("button", { name: /^Drag to read the letter/ })).focus();
    await u.keyboard("{Shift}");
    await waitFor(() => expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/)).toBeInTheDocument(), { timeout: 6000 });
    const all = () => within(stage).getByTestId("cover-text").textContent!.replace(/\s+/g, " ");
    knobOf(stage).focus();
    await openEndings(stage);
    const panel = stage.querySelector(".sp-scrub") as HTMLElement;
    await waitFor(() => expect(panel.querySelectorAll(".sp-scrub-item")).toHaveLength(4));
    const req = log.find((c) => c.path.endsWith("/stream") && (c.body as { mode?: string }).mode === "variants")!;
    expect(req.body).toMatchObject({ mode: "variants", from: "", after: expect.stringMatching(/^The .+ matches what I have built so far\.$/) });
    await u.keyboard("{ArrowRight}{ArrowRight}{ArrowRight}{ArrowRight}");
    // The fourth names a company the CV never mentions: its line says so, and it is shown in the letter in place.
    expect(panel.querySelector("[aria-current]")).toBe(panel.querySelectorAll(".sp-scrub-item")[3]);
    expect(panel).toHaveTextContent("not in your CV or the ad: Google");
    expect(all()).toMatch(/Google/);
    await u.keyboard("{ArrowLeft}{Enter}");
    expect(panel).not.toBeVisible();
    await u.keyboard("{End}");
    expect(all()).toMatch(/^ran in production for two years with no data loss\. In my last role/);
    // Escape keeps the text as it is.
    await u.keyboard("{Home}");
    await openEndings(stage);
    await waitFor(() => expect(panel.querySelectorAll(".sp-scrub-item")).toHaveLength(4));
    await u.keyboard("{ArrowRight}{Escape}{End}");
    expect(all()).toMatch(/^ran in production for two years/);
  }, 20000);

  // final-5 R1: autoplay leaves the knob at the letter's end, where Endings and hold used to do nothing and Esc then closed
  // the writer. There they scrub the last sentence, and Esc leaves only the scrubber.
  it("Cover v2 scrubber at the letter's end: the Endings chip offers endings for the last sentence; Esc keeps the writer open", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    (await within(stage).findByRole("button", { name: /^Drag to read the letter/ })).focus();
    await u.keyboard("{Shift}");
    await waitFor(() => expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/)).toBeInTheDocument(), { timeout: 6000 });
    knobOf(stage).focus();
    await u.keyboard("{End}");
    await openEndings(stage);
    const panel = stage.querySelector(".sp-scrub") as HTMLElement;
    await waitFor(() => expect(panel.querySelectorAll(".sp-scrub-item")).toHaveLength(4));
    const req = log.filter((c) => c.path.endsWith("/stream") && (c.body as { mode?: string }).mode === "variants").at(-1)!;
    expect((req.body as { after: string }).after).toMatch(/[.!?]$/);
    expect((req.body as { from: string }).from.length).toBeGreaterThan(0);
    await u.keyboard("{Escape}");
    expect(panel).not.toBeVisible();
    expect(document.querySelector(".bench.jobs")).toHaveClass("writing");
    // Esc on the knob with nothing open still leaves the writer as it is.
    await u.keyboard("{Escape}");
    expect(document.querySelector(".bench.jobs")).toHaveClass("writing");
  }, 20000);

  it("Cover v2: a saved letter whose empty lists came back null (Firestore) reopens instead of crashing", async () => {
    // final-2 live check: lint, lengths, facts and a check's unsupported list were null on a saved cover, and the page
    // failed to draw ("Cannot read properties of null (reading 'length')").
    await at("#/jobs", async (st) => {
      const real = st.tailoring.bind(st);
      vi.spyOn(st, "tailoring").mockImplementation(async (id: string) => ({ ...(await real(id)), cover: {
        text: "I am applying for the role. I built a fictional thing.", dials: { warmth: 0.5, technical: 0.5, length: 0.5 }, created_at: new Date().toISOString(),
        checks: [{ text: "I am applying for the role. ", supported: true, unsupported: null }, { text: "I built a fictional thing.", supported: false, unsupported: null }],
        letter: { header: ["Sam Sample"], salutation: "Dear Hiring Manager,", sign_off: ["Kind regards,"], words: 10, lint: null, lengths: null, facts: null },
      } as never }));
    });
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    expect(await within(stage).findByText("Dear Hiring Manager,")).toBeInTheDocument();
    expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText("1 claim to check")).toBeInTheDocument();
    // QA fixes 4: and named under the letter, as a link to it.
    expect(within(stage).getByRole("button", { name: "1 claim to check" })).toBeInTheDocument();
    expect(within(stage).getByRole("button", { name: "this claim" })).toHaveAttribute("title", "Not in your CV or the ad.");
    expect(screen.queryByText(/failed to draw/)).toBeNull();
  }, 15000);

  it("final-3 F1/F5: Cover opens straight into a draft that plays itself; a key stops it; own-model tools sit in one menu", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    // No pre-screen: no Write button, no hand-off on the page, no hint sentence; the draft starts at once.
    expect(within(stage).queryByRole("button", { name: "Write a cover note" })).toBeNull();
    expect(within(stage).queryByRole("button", { name: "Copy for Claude" })).toBeNull();
    const text = await within(stage).findByTestId("cover-text");
    await waitFor(() => expect(coverStreams()).toHaveLength(1));
    // Untouched, the knob reads forward on its own.
    await waitFor(() => expect(text.textContent!.trim().split(/\s+/).length).toBeGreaterThan(3), { timeout: 4000 });
    expect(within(stage).queryByText(/press below the knob/)).toBeNull();
    const knob = knobOf(stage);
    knob.focus();
    await u.keyboard("{Shift}");
    const held = text.textContent;
    await new Promise((r) => setTimeout(r, 600));
    expect(text.textContent).toBe(held);
    // The tools behind one quiet menu, every label three words or fewer.
    const menu = within(stage).getByRole("button", { name: "Own model" });
    expect(menu).toHaveAttribute("aria-expanded", "false");
    await u.click(menu);
    const panel = within(stage).getByRole("dialog", { name: "Own model" });
    for (const b of within(panel).getAllByRole("button")) expect((b.textContent ?? "").trim().split(/\s+/).length).toBeLessThanOrEqual(3);
    within(panel).getByRole("button", { name: "Copy for Claude" });
    await u.keyboard("{Escape}");
    expect(menu).toHaveAttribute("aria-expanded", "false");
    expect(document.querySelector(".bench.jobs")).toHaveClass("writing"); // Esc closed the menu, not the writer
  }, 20000);

  it("final-4 N2: the letter's frame is there at open with the stream's line count, so the body never jumps", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    const header = await within(stage).findByTestId("cover-header");
    expect(header).toHaveAttribute("data-draft");
    expect(header).toHaveTextContent(/Subject: Application for /);
    const lines = () => header.querySelector("pre")!.textContent!.split("\n").length;
    const before = lines();
    await waitFor(() => expect(within(stage).getByTestId("cover-header")).not.toHaveAttribute("data-draft"), { timeout: 6000 });
    expect(within(stage).getByTestId("cover-header").querySelector("pre")!.textContent!.split("\n").length).toBe(before);
  }, 15000);

  it("final-4 N10: Focus is the one primary action, exports sit in one menu, and a draft that plays out nudges its knob once", async () => {
    localStorage.removeItem("wl.sp.nudged");
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    const head = (await within(stage).findByText("Cover note", { selector: "h2" })).parentElement!;
    expect([...head.querySelectorAll(".btn.primary")].map((b) => b.textContent)).toEqual(["Focus"]);
    expect(within(head).queryByRole("button", { name: "Copy" })).toBeNull();
    const knob = knobOf(stage);
    // Untouched, the sample draft plays to its end; then the knob nudges, once.
    await waitFor(() => expect(knob).toHaveAttribute("data-nudge"), { timeout: 15000 });
    expect(localStorage.getItem("wl.sp.nudged")).toBe("1");
    await u.click(within(head).getByRole("button", { name: "Export" }));
    within(within(stage).getByRole("dialog", { name: "Export" })).getByRole("button", { name: "Download .tex" });
  }, 25000);

  it("Cover budget: opening Cover warms the tailor and writes nothing ahead on its own", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    // Autoplay stopped at once (any key on the knob), so the whole draft lies past the knob.
    const knob = await within(stage).findByRole("button", { name: /^Drag to read the letter/ });
    knob.focus();
    await u.keyboard("{Shift}");
    await waitFor(() => expect(within(within(stage).getByRole("region", { name: "Checks" })).getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/)).toBeInTheDocument(), { timeout: 6000 });
    expect(sent("POST", "/cover/warm")).toHaveLength(1);
    // The first draft is Gemini's: the playhead says so by colour, no words.
    expect(knob.dataset.source).toBe("gemini");
    // Cover v4 E2: no speculative pre-writes while the owner only reads (there are no dial knobs to pre-write for).
    await new Promise((r) => setTimeout(r, 500));
    expect(log.some((c) => (c.body as { mode?: string })?.mode === "prewrite")).toBe(false);
  }, 20000);

  it("Cover v2: Focus fills the screen and Esc leaves it", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await writeNote(stage, u);
    const focus = within(stage).getByRole("button", { name: "Focus" });
    await u.click(focus);
    const leave = within(stage).getByRole("button", { name: "Leave focus" });
    expect(leave).toHaveAttribute("aria-pressed", "true");
    expect(within(stage).getByRole("region", { name: "Cover note" })).toHaveClass("sp-focus");
    await u.keyboard("{Escape}");
    expect(within(stage).getByRole("button", { name: "Focus" })).toHaveAttribute("aria-pressed", "false");
    expect(within(stage).getByRole("region", { name: "Cover note" })).not.toHaveClass("sp-focus");
  }, 15000);

  it("Cover v2: an uploaded example letter fills the example (style only), and can be removed", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("button", { name: "Write note" }));
    await u.click(await within(stage).findByRole("button", { name: "Own model" }));
    await u.click(await within(stage).findByRole("button", { name: "Prompt and tone" }));
    await u.click(await within(stage).findByRole("button", { name: "Set your prompt" }));
    expect(within(stage).getByText(/^Private\. The claim check still holds/)).toBeInTheDocument();
    await u.upload(within(stage).getByLabelText("Upload example"), new File(["Dear team,\r\n\r\nI like ledgers."], "mine.txt", { type: "text/plain" }));
    await waitFor(() => expect(within(stage).getByLabelText("Example letter")).toHaveValue("Dear team,\n\nI like ledgers."));
    expect(within(stage).getByText("From mine.txt")).toBeInTheDocument();
    expect(log.find((c) => c.path === "/profile/cover/example")).toMatchObject({ m: "PUT", body: { name: "mine.txt" } });
    await u.click(within(stage).getByRole("button", { name: "Remove example" }));
    await waitFor(() => expect(within(stage).getByLabelText("Example letter")).toHaveValue(""));
    expect(within(stage).queryByText("From mine.txt")).toBeNull();
  });

  it("wakes the services once, even under StrictMode", async () => {
    let wakes = 0;
    server.use(http.post(`${API}/wake`, () => { wakes++; return new HttpResponse(null, { status: 204 }); }));
    await at("#/jobs", undefined, true);
    await screen.findByRole("region", { name: "Job stage" });
    expect(wakes).toBe(1);
  });

  it("asks What if beside the market, and Taste accepts a proposal into the profile's dials", async () => {
    await at("#/search");
    await userEvent.setup().click(await screen.findByRole("tab", { name: "More" }));
    const u = userEvent.setup();
    await u.type(await screen.findByLabelText("Skills to add"), "Rust");
    await u.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(sent("POST", "/whatif")[0]?.body).toEqual({ skills: ["Rust"] }));
    location.hash = "#/profile";
    await openMore();
    await u.click(await screen.findByRole("button", { name: /^Accept change to / }));
    await waitFor(() => expect(sent("PATCH", "/profile").map((c) => c.body)).toContainEqual(expect.objectContaining({ weights: expect.objectContaining({ Systems: 0.45 }) })));
  });
});

describe("Watch and Taste fixes (integration QA)", () => {
  it("offers no Watch for a pasted job, and says why a watch failed", async () => {
    await at("#/search", async (s) => {
      await s.paste({ title: "Ledger ML Platform Engineer", company: "Acme Ledger Ltd", text: "ML platform engineer, Kubernetes, Python, model serving." });
      s.watchCompany = async () => { throw new ApiRequestError(404, "not_found", "no company acme"); };
    });
    const u = userEvent.setup();
    await u.clear(await screen.findByLabelText(/^What are you looking for/));
    await u.type(screen.getByLabelText(/^What are you looking for/), "ML platform engineer");
    await u.click(screen.getByRole("button", { name: "Search" }));
    const det = () => screen.getByRole("region", { name: "Result" });
    await u.click(await screen.findByRole("button", { name: "Ledger ML Platform Engineer" }));
    await waitFor(() => expect(within(det()).getByText(/Acme Ledger Ltd/)).toBeInTheDocument());
    expect(within(det()).queryByRole("button", { name: /^Watch / })).toBeNull();
    const table = screen.getByRole("table", { name: "Search results, best match first" });
    const other = within(table).getAllByRole("button").find((b) => b.textContent !== "Ledger ML Platform Engineer")!;
    await u.click(other);
    await u.click(await within(det()).findByRole("button", { name: /^Watch / }));
    expect(await within(det()).findByRole("alert")).toHaveTextContent(/^Couldn't watch .+: no company acme\.$/);
  });

  it("refetches Taste after a CV upload, not on every render", async () => {
    await at("#/profile", (s) => s.deleteProfile());
    expect(await screen.findByText("No CV yet")).toBeInTheDocument();
    const before = sent("GET", "/taste").length;
    await userEvent.setup().upload(screen.getByLabelText("CV file (.tex)"), new File([SAMPLE_TEX], "cv.tex"));
    await screen.findByText("Read 10 bullets from cv.tex.");
    await openMore();
    await waitFor(() => expect(sent("GET", "/taste").length).toBe(before + 1));
    await new Promise((r) => setTimeout(r, 300));
    expect(sent("GET", "/taste").length).toBe(before + 1);
  });
});

describe("Likely hiring soon (JR-22)", () => {
  it("shows watched companies' signals as their own rows, outside the daily count, and unwatches", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const soon = await screen.findByRole("list", { name: "Likely hiring soon" });
    const rows = within(soon).getAllByRole("listitem").filter((li) => li.parentElement === soon);
    expect(rows).toHaveLength(2);
    expect(within(soon).getByRole("list", { name: "Signals for Tidewater Robotics" })).toHaveTextContent("FundingFirst engineering post");
    expect(within(soon).getByRole("link", { name: /^Funding: Companies House/ })).toHaveAttribute("href", expect.stringMatching(/^https:\/\/find-and-update/));
    // Not jobs: no score, and the picked count and list hold only jobs.
    const inbox = await jobInbox();
    const jobs = inbox.top.filter((x) => x.kind !== "hiring_soon").length;
    expect(screen.getByText(/picked today/)).toHaveTextContent(`${jobs}/`);
    expect(within(screen.getByRole("list", { name: "Picked for you" })).queryByText(/Tidewater/)).toBeNull();
    await u.click(within(soon).getByRole("button", { name: "Unwatch Tidewater Robotics" }));
    await waitFor(() => expect(sent("DELETE", "/companies/tidewater-robotics/watch")).toHaveLength(1));
    await waitFor(() => expect(within(screen.getByRole("list", { name: "Likely hiring soon" })).queryByText("Tidewater Robotics")).toBeNull());
  });

  it("shows Watching for a company I already watch", async () => {
    await at("#/search", async (s) => { const r = await s.search({ text: "ML platform engineer", days: 7 }); await s.watchCompany(r.results[0].company.id); });
    const det = await screen.findByRole("region", { name: "Result" });
    expect(await within(det).findByText(/^Watching /)).toBeInTheDocument();
    expect(within(det).queryByRole("button", { name: /^Watch / })).toBeNull();
  });
});

describe("Notify me (JR-32b)", () => {
  afterEach(() => setPushPlatform(browserPush));

  it("asks permission only on click, registers the device, tests and turns off", async () => {
    const push = fakePush();
    const ask = vi.spyOn(push, "requestPermission");
    setPushPlatform(push);
    await at("#/profile");
    await openMore();
    const u = userEvent.setup();
    const btn = await screen.findByRole("button", { name: "Notify me on this device" });
    expect(ask).not.toHaveBeenCalled();
    await u.click(btn);
    expect(ask).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(sent("POST", "/push/devices")[0]?.body).toEqual({ fcm_token: "mock-fcm-token" }));
    expect(await screen.findByText("On for this device")).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Send a test" }));
    await waitFor(() => expect(push.tests).toBe(1));
    await u.click(screen.getByRole("button", { name: "Turn off" }));
    await waitFor(() => expect(sent("DELETE", "/push/devices")[0]?.body).toEqual({ fcm_token: "mock-fcm-token" }));
    expect(await screen.findByRole("button", { name: "Notify me on this device" })).toBeInTheDocument();
  });

  it("says how to unblock when permission is denied, and sends nothing", async () => {
    setPushPlatform(fakePush("default", "denied"));
    await at("#/profile");
    await openMore();
    await userEvent.setup().click(await screen.findByRole("button", { name: "Notify me on this device" }));
    expect(await screen.findByText(/blocked for this site/)).toBeInTheDocument();
    expect(sent("POST", "/push/devices")).toHaveLength(0);
  });
});

describe("Calendar feed (JR-27)", () => {
  it("makes a private https and webcal link, rotates it, and turns it off", async () => {
    await at("#/profile");
    // Connections B: the .ics feed is the fallback for other calendar apps, under More.
    await openMore();
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Make a calendar link" }));
    const input = await screen.findByLabelText("Calendar link");
    expect((input as HTMLInputElement).value).toMatch(new RegExp(`^${API}/calendar/[0-9a-f]+\\.ics$`));
    expect(screen.getByRole("link", { name: "Open in calendar" }).getAttribute("href")).toMatch(/^webcal:\/\/.+\.ics$/);
    const first = (input as HTMLInputElement).value;
    await u.click(screen.getByRole("button", { name: "New link" }));
    await waitFor(() => expect((screen.getByLabelText("Calendar link") as HTMLInputElement).value).not.toBe(first));
    expect(sent("POST", "/calendar/token")).toHaveLength(2);
    await u.click(screen.getByRole("button", { name: "Turn off" }));
    expect(await screen.findByRole("button", { name: "Make a calendar link" })).toBeInTheDocument();
    expect(sent("DELETE", "/calendar/token")).toHaveLength(1);
  });
});

describe("Connections B: Google accounts", () => {
  it("connects an account, writes the Wavelength calendar from it, picks the Docs template and disconnects", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    const conn = await screen.findByRole("region", { name: "Connections" });
    expect(within(conn).queryByText("Calendar feed")).toBeNull();
    const connect = await within(conn).findByRole("button", { name: "Connect a Google account" });
    await waitFor(() => expect(connect).toBeEnabled());
    await u.click(connect);
    const row = await within(conn).findByRole("group", { name: /^Google account .+@/ });
    expect(sent("POST", "/google/connections")[0]?.body).toMatchObject({ code: expect.any(String) });
    await u.click(within(row).getByRole("button", { name: "Use for calendar" }));
    expect(await within(row).findByText(/Writing to your Wavelength calendar/)).toBeInTheDocument();
    expect(sent("POST", `/google/connections/${sentId()}/calendar`)).toHaveLength(1);
    await u.click(within(row).getByRole("button", { name: "Pick Docs template" }));
    expect(await within(row).findByText(/Template: /)).toBeInTheDocument();
    expect(sent("POST", `/google/connections/${sentId()}/template`)[0]?.body).toMatchObject({ file_id: expect.any(String) });
    // The picked doc is also the cover kit's template, so filling a letter uses it.
    await waitFor(() => expect(sent("PUT", "/profile/cover").at(-1)?.body).toMatchObject({ doc_template: expect.any(String) }));
    await u.click(within(row).getByRole("button", { name: /^Disconnect / }));
    await u.click(await within(row).findByRole("button", { name: "Yes, disconnect" }));
    await waitFor(() => expect(within(conn).queryByRole("group", { name: /^Google account / })).toBeNull());
    expect(sent("DELETE", `/google/connections/${sentId()}`)).toHaveLength(1);
  });
});

describe("Connections B: not configured", () => {
  it("hides Google accounts and keeps the paste-a-link Docs template while the api has no OAuth client", async () => {
    await at("#/profile", async (s) => { s.googleConnections = async () => { throw new ApiRequestError(404, "not_found", "not found"); }; });
    const conn = await screen.findByRole("region", { name: "Connections" });
    expect(await within(conn).findByRole("button", { name: "Set the template" })).toBeInTheDocument();
    expect(within(conn).queryByRole("button", { name: "Connect a Google account" })).toBeNull();
  });
});

/** The connected account's id, read from the connect reply the sample store gave. */
const sentId = () => "sample-google-1";

describe("Apply queue", () => {
  const column = (name: string) => screen.getByRole("region", { name: new RegExp(`^${name} \\d+$`) });

  it("lays applications out by state and nudges the ones closing soon", async () => {
    await at("#/queue");
    const rows = await store.applications();
    await waitFor(() => expect(within(column("Shortlist")).getAllByRole("article").length).toBe(rows.filter((r) => r.state === "shortlist").length));
    expect(within(column("Applied")).getAllByRole("article")).toHaveLength(rows.filter((r) => r.state === "applied").length);
    const soon = rows.filter((r) => ["shortlist", "tailoring", "ready"].includes(r.state) && r.closes_at && Date.parse(r.closes_at) - Date.now() <= 3 * 86400e3);
    if (soon.length) expect(screen.getByText("Closing soon")).toBeInTheDocument();
  });

  it("moves a card with the arrow keys and with the move buttons, POSTing each state", async () => {
    await at("#/queue");
    const u = userEvent.setup();
    await waitFor(() => expect(within(column("Shortlist")).getAllByRole("article").length).toBeGreaterThan(0));
    const card = within(column("Shortlist")).getAllByRole("article")[0];
    const title = within(card).getByRole("heading").textContent!;
    const id = card.id.replace("card-", "");
    card.focus();
    await u.keyboard("{ArrowRight}");
    await waitFor(() => expect(sent("POST", `/applications/${id}`)[0]?.body).toEqual({ state: "tailoring" }));
    expect(within(column("Tailoring")).getByRole("heading", { name: title })).toBeInTheDocument();
    await waitFor(() => expect(document.getElementById(`card-${id}`)).toHaveFocus());
    await u.click(screen.getByRole("button", { name: `Move ${title} to Ready` }));
    await waitFor(() => expect(sent("POST", `/applications/${id}`)[1]?.body).toEqual({ state: "ready" }));
    expect(within(column("Ready")).getByRole("heading", { name: title })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(`Moved ${title} to Ready.`));
  });

  it("moves a card by drag and drop", async () => {
    await at("#/queue");
    await waitFor(() => expect(within(column("Shortlist")).getAllByRole("article").length).toBeGreaterThan(0));
    const card = within(column("Shortlist")).getAllByRole("article")[0];
    const id = card.id.replace("card-", "");
    const { fireEvent } = await import("@testing-library/react");
    fireEvent.dragStart(card);
    fireEvent.dragOver(column("Applied"));
    fireEvent.drop(column("Applied"));
    await waitFor(() => expect(sent("POST", `/applications/${id}`)[0]?.body).toEqual({ state: "applied" }));
  });
});

describe("JR-42 CV as it prints", () => {
  const pdfBytes = () => new TextEncoder().encode("%PDF-1.5 cv").buffer as ArrayBuffer;
  const cvRoutes = (cached: "fresh" | "stale" | null, fresh: "ok" | "refused" = "ok") => server.use(
    http.get(`${API}/profile/cv/pdf/cached`, () => { log.push({ m: "GET", path: "/profile/cv/pdf/cached" }); return cached ? new HttpResponse(pdfBytes(), { headers: { "Content-Type": "application/pdf", "X-Cv-Pdf": cached } }) : HttpResponse.json({ code: "not_found", message: "no compiled PDF yet" }, { status: 404 }); }),
    http.post(`${API}/profile/cv/pdf/fresh`, () => { log.push({ m: "POST", path: "/profile/cv/pdf/fresh" }); return fresh === "ok" ? new HttpResponse(pdfBytes(), { headers: { "Content-Type": "application/pdf", "X-Cv-Pdf": "fresh" } }) : HttpResponse.json({ code: "invalid", message: "did not compile", line: 3, errors: ["! Undefined control sequence."] }, { status: 400 }); }),
    http.post(`${API}/profile/cv/warm`, () => { log.push({ m: "POST", path: "/profile/cv/warm" }); return HttpResponse.json({ ok: true }, { status: 202 }); }),
  );
  it("shows the cached PDF at once and compiles nothing, with What we read for the bullets", async () => {
    await at("#/profile", async () => { cvRoutes("fresh"); });
    expect(await screen.findByRole("img", { name: "Your CV as it prints" })).toBeInTheDocument();
    await waitFor(() => expect(sent("POST", "/profile/cv/warm")).toHaveLength(1));
    expect(sent("POST", "/profile/cv/pdf/fresh")).toHaveLength(0);
    expect(sent("POST", "/profile/cv/pdf")).toHaveLength(0);
    await userEvent.setup().click(screen.getByRole("tab", { name: "What we read" }));
    expect(await screen.findByText(/^\d+ bullets$/)).toBeTruthy();
    expect(screen.queryByRole("img", { name: "Your CV as it prints" })).toBeNull();
  });
  it("shows the last compiled paper while the changed source compiles", async () => {
    await at("#/profile", async () => { cvRoutes("stale"); });
    expect(await screen.findByRole("img", { name: "Your CV as it prints" })).toBeInTheDocument();
    await waitFor(() => expect(sent("POST", "/profile/cv/pdf/fresh")).toHaveLength(1));
  });
  it("compiles when nothing is cached", async () => {
    await at("#/profile", async () => { cvRoutes(null); });
    expect(await screen.findByRole("img", { name: "Your CV as it prints" })).toBeInTheDocument();
    expect(sent("POST", "/profile/cv/pdf/fresh")).toHaveLength(1);
  });
  it("falls back to the bullets when the CV does not compile", async () => {
    await at("#/profile", async () => { cvRoutes(null, "refused"); });
    // final-4 N8: two words in the chip, the reason in its title and for screen readers.
    const chip = await screen.findByText("No PDF");
    expect(chip.title).toMatch(/did not compile/);
    expect(chip).toHaveTextContent(/No PDF: .*did not compile/);
    expect(screen.getByText(/^\d+ bullets$/)).toBeTruthy();
    // F15: each bullet sits beside the dial its vector is nearest (the api's tags, named as the spider names them),
    // and the head counts them per dial; a bullet near none shows "–".
    const perDial = screen.getByRole("list", { name: "Bullets per dial" });
    await waitFor(() => expect(within(perDial).getAllByRole("listitem").length).toBeGreaterThan(0));
    expect(within(perDial).getByText("Infra")).toBeInTheDocument();
    expect(sent("GET", "/profile/bullet-dials")).toHaveLength(1);
  });
  it("uses the signed-URL compile when the api has no cache route", async () => {
    await at("#/profile", async (s) => { s.cvPdf = async () => ({ pdf_url: "https://files.test/cv.pdf", pages: 1 }); });
    const frame = await screen.findByTitle("Your CV as it prints");
    expect(frame.getAttribute("src")).toMatch(/^https:\/\/files\.test\/cv\.pdf#toolbar=0/);
  });
});

describe("JR-46 Search tabs", () => {
  it("switches Results, Dials and More without a new request", async () => {
    await at("#/search");
    const u = userEvent.setup();
    await screen.findByRole("table", { name: /Search results/ });
    const n = () => log.filter((c) => c.path === "/search" || c.path === "/activity").length;
    const more = await screen.findByRole("tab", { name: "More" });
    await u.click(more);
    await screen.findByLabelText("Skills to add");
    const before = n();
    for (const name of ["Dials", "Results", "More", "Results"]) await u.click(screen.getByRole("tab", { name }));
    expect(n()).toBe(before);
  });
});

describe("JR-50 phone path", () => {
  it("marks a kept job applied from the Why panel", async () => {
    await at("#/jobs");
    const why = await screen.findByRole("region", { name: "Job overview" }).catch(() => null);
    const btn = await screen.findByRole("button", { name: "Mark applied" });
    expect(why === null || why).toBeTruthy();
    await userEvent.setup().click(btn);
    await waitFor(() => expect(log.some((c) => c.m === "POST" && c.path.startsWith("/applications/") && (c.body as { state?: string })?.state === "applied")).toBe(true));
    expect(await screen.findByText(/Marked .* as applied/)).toBeInTheDocument();
  });
});

describe("JR-49 own spokes", () => {
  it("adds a spoke from a phrase on the Dials radar and removes it", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const stage = await screen.findByRole("region", { name: "Job stage" });
    await u.click(await within(stage).findByRole("tab", { name: "Steer" }));
    await u.type(within(stage).getByRole("textbox", { name: "Add a dial" }), "Robotics");
    await u.click(within(stage).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(sent("POST", "/profile/spokes")[0]?.body).toEqual({ label: "Robotics" }));
    // A new spoke starts at +0.25.
    await waitFor(() => expect(sent("PATCH", "/profile")).toHaveLength(1), { timeout: 4000 });
    const w = (sent("PATCH", "/profile")[0].body as { weights: Record<string, number> }).weights;
    expect(w["own:robotics"]).toBe(0.25);
    const mine = await within(stage).findByRole("list", { name: "Your own dials" }, { timeout: 4000 });
    expect(within(mine).getByText("Robotics")).toBeInTheDocument();
    await u.click(within(mine).getByRole("button", { name: "Remove the Robotics dial" }));
    await waitFor(() => expect(sent("DELETE", "/profile/spokes/own:robotics")).toHaveLength(1), { timeout: 4000 });
    expect(sent("PATCH", "/profile")).toHaveLength(1);
  });
});

describe("Jobs tour (JR-63)", () => {
  it("walks five steps with Next and Back, closes on Escape, and is remembered", async () => {
    localStorage.removeItem("wl.jobs.tour");
    await at("#/jobs");
    await screen.findByRole("list", { name: "Picked for you" });
    expect(screen.queryByRole("dialog")).toBeNull(); // nothing starts by itself under test
    // jsdom has no layout: give every region a size so the tour treats it as on screen.
    const rect = () => ({ x: 10, y: 10, left: 10, top: 10, right: 210, bottom: 110, width: 200, height: 100, toJSON() {} }) as DOMRect;
    const spy = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(rect);
    try {
      act(() => replayTour());
      const u = userEvent.setup();
      const dlg = await screen.findByRole("dialog");
      expect(dlg).toHaveTextContent("Step 1 of 5");
      await u.click(within(dlg).getByRole("button", { name: "Next" }));
      expect(dlg).toHaveTextContent("Step 2 of 5");
      await u.click(within(dlg).getByRole("button", { name: "Back" }));
      expect(dlg).toHaveTextContent("Step 1 of 5");
      for (let i = 0; i < 4; i++) await u.click(within(dlg).getByRole("button", { name: "Next" }));
      expect(dlg).toHaveTextContent("Step 5 of 5");
      expect(within(dlg).getByRole("button", { name: "Done" })).toBeInTheDocument();
      await u.keyboard("{Escape}");
      expect(screen.queryByRole("dialog")).toBeNull();
      expect(localStorage.getItem("wl.jobs.tour")).toBe("done");
    } finally { spy.mockRestore(); }
  });
});

describe("Jobs tour start (e2e-live #7)", () => {
  afterEach(() => { vi.unstubAllEnvs(); localStorage.setItem("wl.jobs.tour", "done"); });
  // final-3 F4: the first screen is the product, so a first visit gets no modal; "Take the tour" still opens it.
  it("never opens by itself on a first visit, only when asked", async () => {
    vi.stubEnv("MODE", "production");
    localStorage.removeItem("wl.jobs.tour");
    const rect = () => ({ x: 10, y: 10, left: 10, top: 10, right: 210, bottom: 110, width: 200, height: 100, toJSON() {} }) as DOMRect;
    const spy = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(rect);
    try {
      await at("#/jobs");
      await screen.findByRole("list", { name: "Picked for you" });
      await new Promise((r) => setTimeout(r, 2500)); // past the old 1.5 s quiet start
      expect(screen.queryByRole("dialog")).toBeNull();
      act(() => replayTour());
      expect(await screen.findByRole("dialog")).toHaveTextContent("Step 1 of 5");
    } finally { spy.mockRestore(); }
  }, 10000);
});

describe("Eligibility (JR-60)", () => {
  it("saves the About you answers privately with PUT /profile/facts, lists lower-cased", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: /^About you:/ }));
    await u.selectOptions(await screen.findByLabelText("Degree"), "bachelor");
    await u.selectOptions(screen.getByLabelText("Class"), "2:1");
    await u.type(screen.getByLabelText("Graduation year"), "2026");
    await u.type(screen.getByLabelText("Right to work without sponsorship"), "GB, ie");
    await u.type(screen.getByLabelText("Languages you speak"), "English");
    await u.click(screen.getByRole("button", { name: "Save answers" }));
    await waitFor(() => expect(sent("PUT", "/profile/facts")).toHaveLength(1));
    expect(sent("PUT", "/profile/facts")[0].body).toMatchObject({ degree_level: "bachelor", degree_class: "2:1", grad_year: 2026, right_to_work: ["gb", "ie"], languages: ["english"], nationalities: null, years_experience: null });
    expect(await screen.findByText(/Saved\. Jobs are checked/)).toBeInTheDocument();
  });

  it("shows a band on the job card and the quoted sentence in Why; a blocker quotes the ad", async () => {
    await at("#/jobs");
    const stage = await screen.findByRole("region", { name: "Today" }).catch(() => document.body);
    // Facts unanswered: the Backend job's years check is "not checked" and says so with the ad's words.
    const card = (await screen.findAllByText("Backend Engineer (Go)"))[0];
    await userEvent.setup().click(card);
    // The fold's body mounts when opened (Expand).
    await userEvent.setup().click(await screen.findByRole("button", { name: /^Can you apply/ }));
    const block = await screen.findByTestId("eligibility");
    expect(block).toHaveTextContent("Not checked");
    expect(block).toHaveTextContent("At least 3 years of experience building backend services.");
    expect(stage).toBeTruthy();
    // 0 years answered: now an essential must-have is contradicted, so the job is blocked and quotes the sentence.
    await store.putFacts({ degree_level: "", degree_subject: "", degree_class: "", grad_year: 0, right_to_work: ["gb"], needs_sponsorship: null, nationalities: null, clearances: null, languages: null, years_experience: 0 });
    const inbox = await store.inbox();
    const el = inbox.top.find((x) => x.event.title === "Backend Engineer (Go)")!.eligibility!;
    expect(el.band).toBe("blocked");
    expect(el.blocker?.quote).toBe("At least 3 years of experience building backend services.");
  });
});

describe("Hide jobs I can't apply to (JR-60)", () => {
  const blockBackend = (s: JobsApi) => s.putFacts({ degree_level: "", degree_subject: "", degree_class: "", grad_year: 0, right_to_work: ["gb"], needs_sponsorship: null, nationalities: null, clearances: null, languages: null, years_experience: 0 });
  beforeEach(() => localStorage.removeItem("wl.jobs.hideBlocked"));
  afterEach(() => localStorage.removeItem("wl.jobs.hideBlocked"));

  it("is off by default: a blocked job stays in the list and nothing is folded", async () => {
    await at("#/jobs", blockBackend);
    expect((await screen.findAllByText("Backend Engineer (Go)")).length).toBeGreaterThan(0);
    expect(await screen.findByRole("checkbox", { name: "Hide jobs I can't apply to", hidden: true })).not.toBeChecked();
    expect(screen.queryByRole("button", { name: /Can't apply/ })).toBeNull();
  });

  it("folds blocked jobs into a counted fold with the quoted sentence, and Show anyway labels and restores the job", async () => {
    await at("#/jobs", blockBackend);
    await screen.findAllByText("Backend Engineer (Go)");
    const u = userEvent.setup();
    // The filters sit under a phone-only fold that jsdom's media handling hides; the checkbox is still the real control.
    fireEvent.click(await screen.findByRole("checkbox", { name: "Hide jobs I can't apply to", hidden: true }));
    const fold = await screen.findByRole("button", { name: /Can't apply \(\d+\)/ });
    await u.click(fold);
    const list = screen.getByRole("list", { name: "Can't apply" });
    const row = within(list).getByText(/Backend Engineer \(Go\)/).closest("li")!;
    expect(row).toHaveTextContent("At least 3 years of experience building backend services.");
    await u.click(within(row).getByRole("button", { name: "Show anyway" }));
    await waitFor(() => expect(sent("POST", "/labels")).toHaveLength(1));
    expect(sent("POST", "/labels")[0].body).toMatchObject({ verdict: "show_anyway" });
    await waitFor(() => expect(screen.queryByText(/Backend Engineer \(Go\)\s*·/)).toBeNull());
    expect(localStorage.getItem("wl.jobs.hideBlocked")).toBe("1");
  });
});

describe("What you want (JR-59)", () => {
  afterEach(() => localStorage.removeItem("wl.jobs.sort"));
  const pf = (hidden = true) => screen.findByRole("group", { name: "Avoid" }, { timeout: 4000 }).then((x) => (hidden ? x : x));

  it("adds and removes an avoid phrase (POST/DELETE /profile/avoid) and skills to learn (PUT /profile/learn)", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    const avoid = await pf();
    await u.type(within(avoid).getByRole("textbox", { name: "Add avoid phrase" }), "gambling");
    await u.click(within(avoid).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(sent("POST", "/profile/avoid")[0]?.body).toEqual({ label: "gambling" }));
    await u.click(await within(await pf()).findByRole("button", { name: "Remove avoid phrase gambling" }));
    await waitFor(() => expect(sent("DELETE", "/profile/avoid/avoid:gambling")).toHaveLength(1));
    const learn = screen.getByRole("group", { name: "Skills to learn" });
    await u.type(within(learn).getByRole("textbox", { name: "Add skill" }), "Rust");
    await u.click(within(learn).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(sent("PUT", "/profile/learn")[0]?.body).toEqual({ skills: ["Rust"] }));
  });

  it("folds avoided jobs away and counts them: 'Hidden by your avoid list (N)'", async () => {
    await at("#/jobs", (s) => s.addAvoid("Backend Engineer"));
    expect(await screen.findByTestId("hidden-by", undefined, { timeout: 4000 })).toHaveTextContent(/Hidden by your avoid list \(\d+\)/);
    expect(screen.queryAllByText("Backend Engineer (Go)").length).toBe(0);
  });

  it("Search can sort by pay (POST /search sort=pay) and says when pay is not stated", async () => {
    await at("#/search");
    const u = userEvent.setup();
    await screen.findAllByText(/pay not stated|£\d+k/, undefined, { timeout: 4000 });
    await u.click(await screen.findByRole("radio", { name: "Pay" }));
    await waitFor(() => expect(sent("POST", "/search").some((c) => (c.body as { sort?: string }).sort === "pay")).toBe(true));
  });

  it("'Pay too low' skips, labels it, and offers to sort Search by pay", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Skip" }));
    await u.click(await screen.findByRole("button", { name: "Pay too low" }));
    await waitFor(() => expect(sent("POST", "/labels").some((c) => (c.body as { verdict?: string }).verdict === "pay_too_low")).toBe(true));
    await u.click(await screen.findByRole("button", { name: "Sort Search by pay" }));
    // Search opens already sorted by pay, and the hint is used up.
    await waitFor(() => expect(sent("POST", "/search").some((c) => (c.body as { sort?: string }).sort === "pay")).toBe(true), { timeout: 4000 });
    expect(localStorage.getItem("wl.jobs.sort")).toBeNull();
  });

  it("'Wrong industry' offers a one-tap avoid of the company", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Skip" }));
    await u.click(await screen.findByRole("button", { name: "Wrong industry" }));
    await u.click(await screen.findByRole("button", { name: /^Avoid “/ }));
    await waitFor(() => expect(sent("POST", "/profile/avoid")).toHaveLength(1));
  });
});

describe("Gmail accounts (JR-70)", () => {
  async function open(prep?: (s: JobsApi) => Promise<unknown>) {
    await at("#/profile", prep);
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Set up Gmail accounts" }));
    return { u, box: await screen.findByRole("group", { name: "Gmail accounts" }) };
  }
  const row = (box: HTMLElement, label: string) => within(box).getByText(label).closest("li") as HTMLElement;
  const current = (r: HTMLElement) => within(r).getByRole("list", { name: "Setup steps" }).querySelector("[aria-current=step]")?.textContent;

  it("each row shows its step; a connected one says it is counting only and what it counted", async () => {
    const { box } = await open();
    await within(box).findByText("Personal Gmail");
    expect(current(row(box, "Personal Gmail"))).toBe("Connected");
    expect(current(row(box, "University"))).toBe("Code");
    expect(within(row(box, "Personal Gmail")).getByText("Counting only")).toBeInTheDocument();
    expect(within(box).getByTestId("dry-acc-main")).toHaveTextContent("14 found: 6 applied, 2 assessment, 1 interview, 2 rejected");
    // Plain labels; the old jargon is gone.
    expect(within(box).queryByText(/Re-pair|dry run|Reset count/i)).toBeNull();
    expect(within(box).getByRole("button", { name: "Recount Personal Gmail" })).toBeInTheDocument();
  });

  it("adds another account in one click; its row walks Copy then Run, with the unverified-app steps behind ?", async () => {
    const { u, box } = await open();
    await within(box).findByText("Personal Gmail");
    await u.click(within(box).getByRole("button", { name: "Add another Gmail" }));
    const form = within(box).getByRole("form", { name: "Add a Gmail account" });
    // A wrong address is stopped before it is sent; the existing one is refused by the api (409).
    await u.type(within(form).getByRole("textbox", { name: "Gmail address" }), "not-an-address");
    await u.click(within(form).getByRole("button", { name: "Add account" }));
    expect(await within(box).findByText(/exactly as Google shows it/)).toBeInTheDocument();
    expect(sent("POST", "/email-ingest/accounts")).toHaveLength(0);
    await u.clear(within(form).getByRole("textbox", { name: "Gmail address" }));
    await u.type(within(form).getByRole("textbox", { name: "Gmail address" }), "alex.example@gmail.com");
    await u.click(within(form).getByRole("button", { name: "Add account" }));
    expect(await within(box).findByText(/already connected/)).toBeInTheDocument();
    await u.clear(within(form).getByRole("textbox", { name: "Gmail address" }));
    await u.type(within(form).getByRole("textbox", { name: "Gmail address" }), "name@example.com");
    await u.type(within(form).getByRole("textbox", { name: "Account label (optional)" }), "Work");
    await u.click(within(form).getByRole("button", { name: "Add account" }));
    await waitFor(() => expect(sent("POST", "/email-ingest/accounts").at(-1)?.body).toEqual({ label: "Work", address: "name@example.com" }));
    await within(box).findByText("Work");
    const work = row(box, "Work");
    expect(current(work)).toBe("Copy");
    expect(within(work).getByText(/Make a copy/)).toBeInTheDocument();
    const link = within(work).getByRole("link", { name: "Open script for Work" });
    expect(link).toHaveAttribute("target", "_blank");
    link.addEventListener("click", (e) => e.preventDefault());
    await u.click(link);
    expect(current(work)).toBe("Run");
    await u.click(within(work).getByRole("button", { name: "About Run setup" }));
    expect(within(work).getByRole("note")).toHaveTextContent(/Advanced.*Go to "Copy of Wavelength Gmail" \(unsafe\).*Allow.*Sign in as name@example\.com/);
    expect(within(box).queryByLabelText("Gmail account token")).toBeNull();
    expect(within(box).getByRole("button", { name: "Three accounts is the most" })).toBeDisabled();
  });

  it("polls while a row waits for its script, so the code box appears without a reload", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let calls = 0;
    const { box } = await open(async (s) => {
      const real = s.emailAccounts.bind(s);
      s.emailAccounts = async () => {
        const l = await real();
        calls++;
        // The script's ask lands after the first two loads.
        return { ...l, accounts: l.accounts.map((a) => (a.id === "acc-uni" && calls < 3 ? { ...a, pairing: null } : a)) };
      };
    });
    await within(box).findByText("University");
    expect(current(row(box, "University"))).toBe("Copy");
    expect(within(box).queryByLabelText(/wants to connect/)).toBeNull();
    // Two 5 s polls: no reload, no Refresh button.
    await act(async () => { vi.advanceTimersByTime(5000); });
    await act(async () => { vi.advanceTimersByTime(5000); });
    expect(await within(box).findByLabelText(/wants to connect/)).toBeInTheDocument();
    expect(current(row(box, "University"))).toBe("Code");
    vi.useRealTimers();
  });

  it("pairs a waiting script by its six-digit code: wrong codes say how many tries are left, the right one connects", async () => {
    const { u, box } = await open();
    expect(await within(box).findByText(/A script for alex\.uni@gmail\.com wants to connect/)).toBeInTheDocument();
    expect(within(box).getByRole("button", { name: "Connect" })).toBeDisabled();
    const input = within(box).getByLabelText(/wants to connect/);
    await u.type(input, "11x1111");
    expect((input as HTMLInputElement).value).toBe("111111");
    await u.click(within(box).getByRole("button", { name: "Connect" }));
    expect(await within(box).findByText(/4 tries left/)).toBeInTheDocument();
    await u.clear(input); await u.type(input, "123456");
    await u.click(within(box).getByRole("button", { name: "Connect" }));
    await waitFor(() => expect(sent("POST", "/email-ingest/accounts/acc-uni/pair").at(-1)?.body).toEqual({ code: "123456" }));
    expect(await within(box).findByText(/alex\.uni@gmail\.com is connected/)).toBeInTheDocument();
    await waitFor(() => expect(within(box).queryByLabelText(/wants to connect/)).toBeNull());
    // Just connected: not a failure line, but when its first check is due.
    expect(current(row(box, "University"))).toBe("Connected");
    expect(within(row(box, "University")).getByText(/^Connected · first check by \d\d:\d\d$/)).toBeInTheDocument();
  });

  it("shows the waiting script's fingerprint beside the code box, so a code from anywhere else is not approved", async () => {
    const { box } = await open();
    const label = await within(box).findByLabelText(/wants to connect/);
    expect(within(box).getByText(/Only approve if you just pressed Run: your script's log shows fingerprint/)).toHaveTextContent("VLHJ-LDTB");
    expect(label).toHaveAccessibleDescription(/VLHJ-LDTB/);
  });

  it("Start reading asks first, says what is kept, then sets the account live from the page", async () => {
    const { u, box } = await open();
    await within(box).findByText("Personal Gmail");
    // Only a connected account can start reading.
    expect(within(box).queryByRole("button", { name: "Start reading University" })).toBeNull();
    await u.click(within(box).getByRole("button", { name: "Start reading Personal Gmail" }));
    const ask = within(box).getByRole("group", { name: "Start reading Personal Gmail" });
    expect(ask).toHaveTextContent(/Never the subject or the text/);
    expect(ask).toHaveTextContent(/Nothing changes an application until you confirm it/);
    expect(sent("PATCH", "/email-ingest/accounts/acc-main")).toHaveLength(0);
    await u.click(within(ask).getByRole("button", { name: "Start reading" }));
    await waitFor(() => expect(sent("PATCH", "/email-ingest/accounts/acc-main").at(-1)?.body).toEqual({ live: true }));
    expect(await within(row(box, "Personal Gmail")).findByText("Reading mail")).toBeInTheDocument();
    expect(within(box).queryByRole("button", { name: "Recount Personal Gmail" })).toBeNull();
    await u.click(within(box).getByRole("button", { name: "Stop reading Personal Gmail" }));
    await waitFor(() => expect(sent("PATCH", "/email-ingest/accounts/acc-main").at(-1)?.body).toEqual({ live: false }));
    expect(await within(row(box, "Personal Gmail")).findByText("Counting only")).toBeInTheDocument();
  });

  it("Move to new copy opens a 15 minute window; the connected copy keeps working", async () => {
    const { u, box } = await open();
    await within(box).findByText("University");
    expect(within(box).queryByRole("button", { name: "Move University to a new copy" })).toBeNull();
    await u.click(within(box).getByRole("button", { name: "Move Personal Gmail to a new copy" }));
    await waitFor(() => expect(sent("POST", "/email-ingest/accounts/acc-main/repair")).toHaveLength(1));
    expect(await within(box).findByText(/Moving to a new copy until \d\d:\d\d/)).toBeInTheDocument();
    expect(within(box).getByText(/The connected copy keeps working/)).toBeInTheDocument();
    expect(current(row(box, "Personal Gmail"))).toBe("Copy");
    expect(within(box).queryByRole("button", { name: "Move Personal Gmail to a new copy" })).toBeNull();
  });

  it("shows no calendar writer control; removing one calls DELETE", async () => {
    const { u, box } = await open();
    await within(box).findByText("University");
    expect(within(box).queryByRole("checkbox", { name: "Writes the calendar" })).toBeNull();
    await u.click(within(box).getByRole("button", { name: "Remove University" }));
    await waitFor(() => expect(sent("DELETE", "/email-ingest/accounts/acc-uni")).toHaveLength(1));
  });

  it("Connections counts connected and setting-up accounts, and LinkedIn alerts ride on the connected script", async () => {
    await at("#/profile");
    const conn = await screen.findByRole("region", { name: "Connections" });
    expect(await within(conn).findByText("1 connected, 1 setting up")).toBeInTheDocument();
    expect(await within(conn).findByText(/^via Personal Gmail · \d+ jobs? received$/)).toBeInTheDocument();
    expect(within(conn).queryByRole("button", { name: "Set up the Gmail script" })).toBeNull();
  });

  it("with no connected Gmail, LinkedIn alerts still offer their own setup", async () => {
    await at("#/profile", async (s) => { s.emailAccounts = async () => ({ max: 3, accounts: [] }); });
    const conn = await screen.findByRole("region", { name: "Connections" });
    expect(await within(conn).findByRole("button", { name: "Set up the Gmail script" })).toBeInTheDocument();
  });
});

describe("Queue and mail (JR-70)", () => {
  it("shows an assessment column with the deadline, the quoted sentence and the link as its host", async () => {
    await at("#/queue");
    const col = await screen.findByRole("heading", { name: /^Assessment/ });
    expect(col).toBeInTheDocument();
    const notes = await screen.findAllByTestId("mail-note");
    expect(notes[0]).toHaveTextContent("HackerRank");
    expect(notes[0]).toHaveTextContent("Please complete the test within 48 hours of this email.");
    const link = within(notes[0]).getByRole("link", { name: "Open on hackerrank.com" });
    expect(link).toHaveAttribute("href", "https://www.hackerrank.com/test/abc123");
    expect(link).toHaveAttribute("rel", expect.stringContaining("noopener"));
    // No deadline in the mail: say so, never guess.
    expect(notes.some((n) => n.textContent?.includes("deadline not found"))).toBe(true);
  });

  it("lists mail suggestions: Confirm applies one (a rejection becomes a badge), Dismiss drops one, and unread mail is counted", async () => {
    await at("#/queue");
    const box = await screen.findByRole("region", { name: "From your mail" });
    expect(within(box).getByText(/1 unread/)).toBeInTheDocument();
    const u = userEvent.setup();
    const list = within(box).getByRole("list", { name: "Suggestions from your mail" });
    // The quote and the reason are behind each suggestion's "?".
    let said = "";
    for (const b of within(list).getAllByRole("button", { name: "About this suggestion" })) { await u.click(b); said += list.textContent; }
    expect(said).toContain("Unfortunately we will not be taking your application further.");
    expect(said).toContain("It could be about more than one of your applications.");
    // Two show at once; the third is behind "1 more suggestion".
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    await u.click(within(box).getByRole("button", { name: "1 more suggestion" }));
    const third = within(within(box).getByRole("list", { name: "Suggestions from your mail" })).getAllByRole("button", { name: "About this suggestion" }).at(-1)!;
    await u.click(third);
    expect(within(box).getByRole("list", { name: "Suggestions from your mail" })).toHaveTextContent("confirming adds it as a new one");
    await u.click(within(list).getAllByRole("button", { name: "Confirm" })[0]);
    await waitFor(() => expect(sent("POST", "/mail/proposals/pr-1/confirm")).toHaveLength(1));
    expect(await screen.findByText("Rejected", { selector: ".pill" })).toBeInTheDocument();
    // An ambiguous suggestion cannot be confirmed until the owner says which application it is about; the choice is sent.
    const l2 = within(box).getByRole("list", { name: "Suggestions from your mail" });
    const amb = within(l2).getAllByRole("listitem").find((li) => li.textContent?.includes("Northgate"))!;
    expect(within(amb).getByRole("button", { name: "Confirm" })).toBeDisabled();
    await u.selectOptions(within(amb).getByRole("combobox"), within(amb).getAllByRole("option")[1]);
    await u.click(within(amb).getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(sent("POST", "/mail/proposals/pr-2/confirm")[0]?.body).toMatchObject({ application_id: expect.any(String) }));
    const left = within(within(box).getByRole("list", { name: "Suggestions from your mail" })).getAllByRole("listitem");
    await u.click(within(left.find((li) => li.textContent?.includes("Brightwell"))!).getByRole("button", { name: "Dismiss" }));
    await waitFor(() => expect(sent("POST", "/mail/proposals/pr-3/dismiss")).toHaveLength(1));
  });
});

// Live check 2026-12-05: a re-search kept an other-role job selected (Twilio, in a shut fold), so the Result panel
// showed a row the list did not.
describe("search selection", () => {
  it("keeps a shown row, drops an other-role one for the first of the role's jobs", () => {
    const h = (id: string, other = false) => ({ event_id: id, ...(other ? { other_role: true } : {}) }) as unknown as Parameters<typeof shownSel>[0]["results"][number];
    const data = { results: [h("a"), h("b"), h("x", true)], older: [h("o")] };
    expect(shownSel(data, "b")).toBe("b");
    expect(shownSel(data, "o")).toBe("o");
    expect(shownSel(data, "x")).toBe("a");
    expect(shownSel(data, "gone")).toBe("a");
    expect(shownSel({ results: [h("x", true)] }, null)).toBe("x");
    expect(shownSel({ results: [] }, "a")).toBeNull();
  });
});

describe("live 07:38: a linked job opens itself, not the list's first", () => {
  it("a job pasted after the inbox loaded opens on #/tailor/<id>", async () => {
    await at("#/jobs");
    const why = await screen.findByRole("region", { name: "Job overview" });
    await waitFor(() => expect(why.textContent).toMatch(/\S/));
    const r = await store.captureJob({ text: "Lighthouse Systems Engineer\nFernhill Lighthouses\nRun the lamp scheduler." });
    location.hash = `#/tailor/${r.event_id}`;
    await waitFor(() => expect(screen.getByRole("region", { name: "Job overview" }).textContent).toContain("Lighthouse Systems Engineer"), { timeout: 8000 });
  }, 15000);
});
