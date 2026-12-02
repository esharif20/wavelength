import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { server } from "./server";
import { API } from "./fixtures";
import { App } from "../App";
import { SessionProvider } from "../lib/session";
import { devAuth } from "../lib/auth";
import type { LiveSource } from "../lib/feed";
import { createSampleStore } from "../lib/jobstore";
import type { JobsApi } from "../lib/jobsapi";
import { jobHandlers } from "../mock/jobs";
import { parseBullets, substitute } from "../lib/tex";
import { SAMPLE_TEX } from "../lib/jobsample";

const live: LiveSource = { deliveries: () => () => {}, runs: () => () => {} };
let store: JobsApi;
let log: { m: string; path: string; body?: unknown }[];

/** The owner (dev auth) at a hash route, with the Job Radar api answered over HTTP by a fresh sample store. */
async function at(hash: string, prep?: (s: JobsApi) => Promise<unknown>) {
  store = createSampleStore();
  if (prep) await prep(store);
  log = [];
  server.use(...jobHandlers(API, () => store, (m, path, body) => log.push({ m, path, body })));
  location.hash = hash;
  render(<SessionProvider auth={devAuth} live={live}><App /></SessionProvider>);
}
const sent = (m: string, path: string) => log.filter((c) => c.m === m && c.path === path);

describe("Radar switch", () => {
  it("moves from the Research Radar to the Job inbox and swaps the view links", async () => {
    await at("#/steer");
    const nav = screen.getAllByRole("navigation", { name: "Views" })[0];
    expect(within(nav).getByRole("link", { name: "Steer" })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole("radio", { name: "Job" }));
    await waitFor(() => expect(location.hash).toBe("#/jobs"));
    const nav2 = screen.getAllByRole("navigation", { name: "Views" })[0];
    expect(within(nav2).getByRole("link", { name: "Inbox" })).toBeInTheDocument();
    expect(within(nav2).queryByRole("link", { name: "Steer" })).toBeNull();
  });
});

describe("Profile onboarding", () => {
  it("uploads a .tex, shows the parsed bullets, and the setup steps tick", async () => {
    await at("#/profile", (s) => s.deleteProfile());
    expect(await screen.findByText("No CV yet")).toBeInTheDocument();
    const file = new File([SAMPLE_TEX], "cv.tex", { type: "text/x-tex" });
    await userEvent.setup().upload(screen.getByLabelText("CV file (.tex)"), file);
    expect(await screen.findByText("Read 10 bullets from cv.tex.")).toHaveAttribute("role", "status");
    expect(sent("POST", "/profile/cv")[0].body).toEqual({ tex: SAMPLE_TEX });
    expect(screen.getByText(/Read from your CV · 10 bullets/)).toBeInTheDocument();
  });

  it("rejects a file that is not .tex without sending it", async () => {
    await at("#/profile", (s) => s.deleteProfile());
    await screen.findByText("No CV yet");
    await userEvent.setup({ applyAccept: false }).upload(screen.getByLabelText("CV file (.tex)"), new File(["x"], "cv.pdf"));
    expect(await screen.findByRole("alert")).toHaveTextContent("isn't a .tex file");
    expect(sent("POST", "/profile/cv")).toHaveLength(0);
  });

  it("PATCHes stretch from the keyboard and the target role on submit", async () => {
    await at("#/profile");
    const u = userEvent.setup();
    const dial = await screen.findByRole("slider", { name: "Stretch" });
    expect(dial).toHaveAttribute("aria-valuetext", "30% toward ML platform engineer");
    dial.focus();
    await u.keyboard("{ArrowRight}");
    await waitFor(() => expect(sent("PATCH", "/profile")[0]?.body).toEqual({ stretch: 0.35 }));
    const role = screen.getByLabelText("Target role");
    await u.clear(role);
    await u.type(role, "Data engineer{Enter}");
    await waitFor(() => expect(sent("PATCH", "/profile").map((c) => c.body)).toContainEqual({ target_role: "Data engineer" }));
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

describe("Inbox", () => {
  const cards = () => within(screen.getByRole("list", { name: "Picked for you" })).queryAllByRole("article");
  const keepable = () => cards().find((c) => within(c).queryByRole("button", { name: "Keep" }))!;

  it("shows the day's picks as cards with a why line and requirement fit, the rest folded below the line", async () => {
    await at("#/jobs");
    await waitFor(() => expect(cards().length).toBeGreaterThan(0));
    const inbox = await store.inbox();
    expect(cards()).toHaveLength(inbox.top.length);
    expect(within(cards()[0]).getByText(/^Matched 0\.\d\d ≥ bar 0\.60: your CV/)).toBeInTheDocument();
    expect(within(cards()[0]).getByText(/requirements met by your bullets/)).toBeInTheDocument();
    const fold = screen.getByRole("button", { name: `Below the line (${inbox.below.items.length})` });
    expect(fold).toHaveAttribute("aria-expanded", "false");
    await userEvent.setup().click(fold);
    expect(fold).toHaveAttribute("aria-expanded", "true");
    expect(screen.getAllByText(/below the bar|over the daily cap/).length).toBe(inbox.below.items.length);
    // Details pair each requirement with the CV bullet that best meets it.
    expect(within(screen.getByRole("list", { name: "Requirement fit" })).getAllByRole("listitem").length).toBe(inbox.top[0].requirement_fit!.length);
  });

  it("keeps a job: POSTs shortlist and offers Tailor", async () => {
    await at("#/jobs");
    await waitFor(() => expect(cards().length).toBeGreaterThan(0));
    const card = keepable();
    const title = within(card).getByRole("heading").textContent!;
    await userEvent.setup().click(within(card).getByRole("button", { name: "Keep" }));
    const id = (await store.inbox()).top.find((x) => x.event.title === title)!.event_id;
    await waitFor(() => expect(sent("POST", `/applications/${id}`)[0]?.body).toEqual({ state: "shortlist" }));
    expect(await within(card).findByRole("link", { name: /Tailor/ })).toHaveAttribute("href", `#/tailor/${id}`);
  });

  it("skips with a one-tap reason, removes the card, and Undo brings it back", async () => {
    await at("#/jobs");
    await waitFor(() => expect(cards().length).toBeGreaterThan(0));
    const u = userEvent.setup();
    const card = keepable();
    const title = within(card).getByRole("heading").textContent!;
    const n = cards().length;
    await u.click(within(card).getByRole("button", { name: "Skip" }));
    await u.click(within(card).getByRole("button", { name: "Too senior" }));
    await waitFor(() => expect(cards()).toHaveLength(n - 1));
    const post = log.find((c) => c.m === "POST" && c.path.startsWith("/applications/"));
    expect(post?.body).toEqual({ state: "skipped", skip_reason: "too_senior" });
    expect(screen.getByText(`Skipped ${title}: Too senior.`)).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(log.filter((c) => c.path === post!.path).map((c) => c.body)).toContainEqual({ state: "new" }));
    await waitFor(() => expect(cards()).toHaveLength(n));
  });

  it("filters by posting age", async () => {
    await at("#/jobs");
    await waitFor(() => expect(cards().length).toBeGreaterThan(0));
    const inbox = await store.inbox();
    const day = inbox.top.filter((x) => Date.now() - Date.parse(x.event.published_at) <= 24 * 3600e3).length;
    expect(day).toBeLessThan(inbox.top.length);
    await userEvent.setup().click(screen.getByRole("radio", { name: "24 h" }));
    await waitFor(() => expect(cards()).toHaveLength(day));
  });

  it("pastes a job through a dialog that returns focus", async () => {
    await at("#/jobs");
    const u = userEvent.setup();
    const open = await screen.findByRole("button", { name: "Paste a job" });
    await u.click(open);
    const dlg = screen.getByRole("dialog", { name: "Paste a job" });
    expect(within(dlg).getByLabelText("Job title")).toHaveFocus();
    await u.click(within(dlg).getByRole("button", { name: "Add job" }));
    expect(within(dlg).getByRole("alert")).toHaveTextContent("Add a title");
    await u.type(within(dlg).getByLabelText("Job title"), "Platform Engineer");
    await u.type(within(dlg).getByLabelText("Company"), "Acme Rail");
    await u.type(within(dlg).getByLabelText("Posting text"), "- Kubernetes in production\n- Go or Python services\n- On-call experience");
    await u.click(within(dlg).getByRole("button", { name: "Add job" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(sent("POST", "/jobs/paste")[0].body).toEqual({ title: "Platform Engineer", company: "Acme Rail", text: "- Kubernetes in production\n- Go or Python services\n- On-call experience" });
    expect(screen.getByText(/Added Platform Engineer/)).toBeInTheDocument();
    expect(open).toHaveFocus();
  });
});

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
