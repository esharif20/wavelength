import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { server } from "../../test/server";
import { API } from "../../test/fixtures";
import { App } from "../../App";
import { SessionProvider } from "../../lib/session";
import { devAuth } from "../../lib/auth";
import type { LiveSource } from "../../lib/feed";
import { createSampleStore } from "../../lib/jobstore";
import type { JobsApi } from "../../lib/jobsapi";
import { jobHandlers } from "../../mock/jobs";

const live: LiveSource = { deliveries: () => () => {}, runs: () => () => {} };
let log: { m: string; path: string }[];
const sent = (m: string, path: string) => log.filter((c) => c.m === m && c.path === path);

async function profile(search = "", gmail = true) {
  const store: JobsApi = createSampleStore();
  // A connected Gmail script already forwards alerts, which hides this setup: these tests start without one.
  if (!gmail) store.emailAccounts = async () => ({ max: 3, accounts: [] });
  log = [];
  server.use(...jobHandlers(API, () => store, (m, path) => log.push({ m, path })));
  history.replaceState(null, "", `/${search}#/profile`);
  return render(<SessionProvider auth={devAuth} live={live}><App /></SessionProvider>);
}

describe("LinkedIn alerts (JR-34)", () => {
  afterEach(() => history.replaceState(null, "", "/"));

  it("makes a token, shows the 6 setup steps, rotates it and turns it off", async () => {
    await profile("", false);
    await userEvent.setup().click(await screen.findByRole("button", { name: "Set up the Gmail script" }));
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Make token" }));
    const input = (await screen.findByLabelText("Email-ingest token")) as HTMLInputElement;
    expect(input.value).toMatch(/^[0-9a-f]{48}$/);
    const steps = screen.getByRole("list", { name: "Set up the Gmail script" });
    expect(steps.querySelectorAll("li")).toHaveLength(6);
    expect(screen.getByRole("link", { name: "script.new" }).getAttribute("href")).toBe("https://script.new");
    expect(steps.textContent).toContain(API);
    expect(steps.textContent).toMatch(/every 15 minutes/);

    const first = input.value;
    await u.click(screen.getByRole("button", { name: "Rotate" }));
    await waitFor(() => expect((screen.getByLabelText("Email-ingest token") as HTMLInputElement).value).not.toBe(first));
    expect(await screen.findByText(/old one stops working/)).toBeInTheDocument();
    expect(sent("POST", "/email-ingest/token")).toHaveLength(2);

    await u.click(screen.getByRole("button", { name: "Turn off alerts" }));
    expect(await screen.findByRole("button", { name: "Make token" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Email-ingest token")).toBeNull();
    expect(sent("DELETE", "/email-ingest/token")).toHaveLength(1);
  });

  it("is hidden with the sample profile (public visitors and sandbox)", async () => {
    await profile("?jobs=sample");
    await screen.findByRole("button", { name: /delete/i });
    // JR-62: Connections shows in sample mode too; the token is made only when asked for.
    expect(screen.getByRole("region", { name: "Connections" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Make token" })).toBeNull();
  });

  it("has no axe violations with the token and steps shown (contrast needs a real browser)", async () => {
    const { container } = await profile("", false);
    await userEvent.setup().click(await screen.findByRole("button", { name: "Set up the Gmail script" }));
    await userEvent.setup().click(await screen.findByRole("button", { name: "Make token" }));
    await screen.findByLabelText("Email-ingest token");
    const axe = (await import("axe-core")).default;
    const section = document.getElementById("li-title")!.parentElement!;
    const r = await axe.run(section, { rules: { "color-contrast": { enabled: false } } });
    expect(r.violations.map((v) => `${v.id}: ${v.nodes[0].html}`)).toEqual([]);
    expect(container).toBeTruthy();
  });
});
