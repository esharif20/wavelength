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
