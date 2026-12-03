import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { server } from "../../test/server";
import { API } from "../../test/fixtures";
import { App } from "../../App";
import { SessionProvider } from "../../lib/session";
import { devAuth, type AuthAdapter } from "../../lib/auth";
import type { LiveSource } from "../../lib/feed";
import { createSampleStore } from "../../lib/jobstore";
import { jobHandlers } from "../../mock/jobs";
import { parseHash } from "../../lib/route";
import { shareTargetHash, trimSiteSuffix, rewriteShareTarget } from "./capture";
import { bookmarkletHref } from "./CaptureBookmarklet";

const live: LiveSource = { deliveries: () => () => {}, runs: () => () => {} };
let bodies: unknown[];

async function open(hash: string, auth: AuthAdapter = devAuth, search = "") {
  const store = createSampleStore();
  bodies = [];
  server.use(...jobHandlers(API, () => store, (_m, path, b) => { if (path === "/jobs/capture") bodies.push(b); }));
  history.replaceState(null, "", `/${search}${hash}`);
  return render(<SessionProvider auth={auth} live={live}><App /></SessionProvider>);
}
const URL1 = "https://www.linkedin.com/jobs/view/123";

describe("capture routing and helpers (JR-45)", () => {
  afterEach(() => history.replaceState(null, "", "/"));

  it("parses the query inside the hash, including raw slashes", () => {
    const r = parseHash(`#/capture?u=${encodeURIComponent(URL1)}&t=Eng%20%7C%20LinkedIn&s=a/b`);
    expect(r.view).toBe("capture");
    expect(r.query).toEqual({ u: URL1, t: "Eng | LinkedIn", s: "a/b" });
    expect(parseHash("#/tailor/x%2Fy")).toEqual({ view: "tailor", arg: "x/y" });
  });

  it("rewrites the share-target path, falling back to a url in text", () => {
    expect(shareTargetHash("/", "?url=x")).toBeNull();
    const h = shareTargetHash("/capture", `?title=Eng&text=${encodeURIComponent("Look at this https://example.com/job/1 nice")}`)!;
    expect(h.startsWith("/#/capture?")).toBe(true);
    expect(parseHash(h.slice(2)).query?.u).toBe("https://example.com/job/1");
    expect(shareTargetHash("/capture", `?url=${encodeURIComponent(URL1)}&text=hi`)).toContain(`u=${encodeURIComponent(URL1)}`);
    history.replaceState(null, "", `/capture?url=${encodeURIComponent(URL1)}&title=T`);
    rewriteShareTarget();
    expect(location.pathname).toBe("/");
    expect(location.hash).toContain("#/capture?u=");
  });

  it("trims a trailing site suffix", () => {
    expect(trimSiteSuffix("Staff Engineer at Acme | LinkedIn")).toBe("Staff Engineer at Acme");
    expect(trimSiteSuffix("Engineer - Indeed")).toBe("Engineer");
    expect(trimSiteSuffix("Engineer | Acme Careers")).toBe("Engineer | Acme Careers");
  });

  it("builds a javascript: bookmarklet that opens the encoded capture url", () => {
    const h = bookmarkletHref("https://wavelength-es01.web.app");
    expect(h.startsWith("javascript:")).toBe(true);
    expect(h).toContain("https://wavelength-es01.web.app/#/capture?u=");
    expect(h).toContain("encodeURIComponent(location.href)");
    expect(h).toContain("slice(0,4000)");
  });
});

describe("CaptureSheet one box (JR-45)", () => {
  afterEach(() => history.replaceState(null, "", "/"));
  const hash = `#/capture?u=${encodeURIComponent(URL1)}&t=${encodeURIComponent("Staff Engineer | LinkedIn")}&s=${encodeURIComponent("We build things")}`;
  const GH = "https://boards.greenhouse.io/fictionalco/jobs/42";

  it("sends the bookmarklet's selection as text with the page link and title, then opens Tailor", async () => {
    await open(hash);
    const box = (await screen.findByLabelText("Job link or ad text")) as HTMLTextAreaElement;
    expect(box.value).toBe("We build things");
    await userEvent.setup().click(screen.getByRole("button", { name: "Add and open in Tailor" }));
    await waitFor(() => expect(location.hash).toMatch(/^#\/tailor\//));
    expect(bodies).toEqual([{ url: URL1, text: "We build things", title: "Staff Engineer", state: "new" }]);
  });

  it("sends a pasted link alone as url", async () => {
    await open("#/capture");
    const u = userEvent.setup();
    await u.type(await screen.findByLabelText("Job link or ad text"), GH);
    await u.click(screen.getByRole("button", { name: "Add and open in Tailor" }));
    await waitFor(() => expect(location.hash).toMatch(/^#\/tailor\//));
    expect(bodies).toEqual([{ url: GH, state: "new" }]);
  });

  it("sends pasted ad text, Applied with a date", async () => {
    await open("#/capture");
    const u = userEvent.setup();
    await u.type(await screen.findByLabelText("Job link or ad text"), "Platform Engineer{enter}Fictional Co{enter}- Go");
    await u.click(screen.getByLabelText("Applied"));
    const d = screen.getByLabelText("Applied on") as HTMLInputElement;
    expect(d.value).toMatch(/^\d{4}-\d\d-\d\d$/);
    await u.clear(d); await u.type(d, "2026-11-30");
    await u.click(screen.getByRole("button", { name: "Add and open in Tailor" }));
    await waitFor(() => expect(location.hash).toMatch(/^#\/tailor\//));
    expect(bodies[0]).toEqual({ text: "Platform Engineer\nFictional Co\n- Go", state: "applied", applied_at: "2026-11-30" });
  });

  it("asks for something before posting, and shows the api error message", async () => {
    await open("#/capture");
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Add and open in Tailor" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Paste a job link or the ad text first.");
    expect(bodies).toEqual([]);
    server.use(http.post(`${API}/jobs/capture`, () => HttpResponse.json({ code: "not_found", message: "greenhouse has no open posting at that link" }, { status: 404 })));
    await u.type(screen.getByLabelText("Job link or ad text"), GH);
    await u.click(screen.getByRole("button", { name: "Add and open in Tailor" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("greenhouse has no open posting at that link");
  });

  it("asks a signed-out visitor to sign in instead of offering Add", async () => {
    const out: AuthAdapter = { ...devAuth, onChange(cb) { cb(null); return () => {}; } };
    await open(hash, out);
    expect(await screen.findByRole("button", { name: "Sign in to add this job" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add and open in Tailor" })).toBeNull();
  });
});

describe("CaptureBookmarklet on Profile (JR-45)", () => {
  afterEach(() => history.replaceState(null, "", "/"));

  it("sets a javascript: href from the app origin", async () => {
    await open("#/profile");
    await userEvent.setup().click(await screen.findByRole("button", { name: /^\W*More$/ }));
    const a = await screen.findByRole("link", { name: "Add to Wavelength" });
    await waitFor(() => expect(a.getAttribute("href")).toMatch(/^javascript:/));
    expect(a.getAttribute("href")).toContain(`${location.origin}/#/capture?u=`);
    expect(screen.getByText(/no share target on iOS/)).toBeInTheDocument();
  });

  it("is hidden with the sample profile", async () => {
    await open("#/profile", devAuth, "?jobs=sample");
    await screen.findByRole("button", { name: /delete/i });
    expect(screen.queryByText("Add jobs from any site")).toBeNull();
  });
});
