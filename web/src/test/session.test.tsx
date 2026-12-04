import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { server } from "./server";
import { API, delivery, sub } from "./fixtures";
import { App } from "../App";
import { SessionProvider } from "../lib/session";
import { devAuth, type AuthAdapter, type AuthUser } from "../lib/auth";
import type { LiveSource } from "../lib/feed";

function fakeAuth(initial: AuthUser | null) {
  const signIn = vi.fn(async () => {});
  const auth: AuthAdapter = {
    onChange: (cb) => { cb(initial); return () => {}; },
    signIn, signOut: async () => {}, idToken: async () => "tok",
  };
  return { auth, signIn };
}

const calls: Parameters<LiveSource["deliveries"]>[0][] = [];
const live: LiveSource = {
  deliveries: (who, cb) => { calls.push(who); cb([delivery]); return () => {}; },
  runs: (cb) => { cb([]); return () => {}; },
};

const sandboxSub = { ...sub, id: "sub1", owner_uid: "sandbox" };

beforeEach(() => { calls.length = 0; sessionStorage.clear(); });

describe("sign-in and sandbox", () => {
  it("public visitor: Google button, sandbox flow, then sandbox token (not credentials) on later calls", async () => {
    const { auth, signIn } = fakeAuth(null);
    const seen: Record<string, string | null>[] = [];
    server.use(
      http.post(`${API}/sandbox`, () => HttpResponse.json({ subscription: sandboxSub, token: "sbx-1" })),
      http.get(`${API}/concepts`, ({ request }) => {
        seen.push({ sandbox: request.headers.get("X-Sandbox-Token"), dev: request.headers.get("X-Dev-User"), bearer: request.headers.get("Authorization") });
        return HttpResponse.json([]);
      }),
    );
    render(<SessionProvider auth={auth} live={live}><App /></SessionProvider>);
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Sign in with Google" }));
    expect(signIn).toHaveBeenCalledOnce();

    await u.click(await screen.findByRole("button", { name: "Start a sandbox" }));
    expect(await screen.findByText("sandbox", { selector: "span.ml-2" })).toBeInTheDocument();
    expect(calls[0]).toEqual({ subId: "sub1", sandbox: true });
    await waitFor(() => expect(seen.length).toBeGreaterThan(0));
    expect(seen.at(-1)).toEqual({ sandbox: "sbx-1", dev: null, bearer: null });
  });

  it("surfaces the one-sandbox-per-IP rate limit", async () => {
    const { auth } = fakeAuth(null);
    server.use(http.post(`${API}/sandbox`, () => HttpResponse.json({ code: "rate_limited", message: "slow" }, { status: 429 })));
    render(<SessionProvider auth={auth} live={live}><App /></SessionProvider>);
    await userEvent.setup().click(await screen.findByRole("button", { name: "Start a sandbox" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("one sandbox per address every 10 minutes");
  });

  it("signed-in but not allowlisted (403) gets the public view", async () => {
    server.use(http.get(`${API}/subscriptions`, () => HttpResponse.json({ code: "forbidden", message: "no" }, { status: 403 })));
    const { auth } = fakeAuth({ uid: "u1", email: "me@example.com" });
    render(<SessionProvider auth={auth} live={live}><App /></SessionProvider>);
    expect(await screen.findByRole("button", { name: "Start a sandbox" })).toBeInTheDocument();
    expect(screen.getByText(/me@example.com · sandbox/)).toBeInTheDocument();
  });

  // 2026-12-04: signing in from the public view sent the owner probe without the user's credential (401), so the
  // owner stayed on the sample until a reload.
  it("signing in from the public view probes the allowlist with the user's credential", async () => {
    let push: (u: AuthUser | null) => void = () => {};
    const auth: AuthAdapter = {
      onChange: (cb) => { push = cb; cb(null); return () => {}; },
      signIn: async () => {}, signOut: async () => {}, idToken: async () => "tok",
    };
    const probes: (string | null)[] = [];
    server.use(http.get(`${API}/subscriptions`, ({ request }) => {
      const who = request.headers.get("X-Dev-User") ?? request.headers.get("Authorization");
      probes.push(who);
      return who ? HttpResponse.json([]) : HttpResponse.json({ code: "unauthenticated", message: "no" }, { status: 401 });
    }));
    render(<SessionProvider auth={auth} live={live}><App /></SessionProvider>);
    await screen.findByRole("button", { name: "Sign in with Google" });
    act(() => push({ uid: "u1", email: "me@example.com" }));
    await waitFor(() => expect(probes.length).toBeGreaterThan(0));
    expect(probes[0]).not.toBeNull();
    expect(await screen.findByText(/me@example.com · allowlisted/)).toBeInTheDocument();
  });

  it("allowlisted owner lands on Jobs when no page is named", async () => {
    location.hash = "";
    render(<SessionProvider auth={devAuth} live={live}><App /></SessionProvider>);
    await waitFor(() => expect(location.hash).toBe("#/jobs"));
  });

  it("allowlisted owner sees saved subscriptions and reads feed by owner uid", async () => {
    location.hash = "#/steer";
    render(<SessionProvider auth={devAuth} live={live}><App /></SessionProvider>);
    expect(await screen.findByLabelText("Subscription")).toHaveValue("efficient inference");
    expect(screen.getByText(/dev-user@dev.local · allowlisted/)).toBeInTheDocument();
    expect(calls[0]).toEqual({ ownerUid: "dev-user" });
  });

  // final-4 N9: the address, access and build sit behind one account button, not inline in the header.
  it("folds the account, its access and the build into one menu", async () => {
    location.hash = "#/jobs";
    render(<SessionProvider auth={devAuth} live={live}><App /></SessionProvider>);
    const btn = await screen.findByRole("button", { name: "Account: dev-user@dev.local" });
    expect(btn).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByText(/dev-user@dev.local · allowlisted/).closest("#acct-menu")).not.toBeVisible();
    await userEvent.setup().click(btn);
    expect(btn).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText(/dev-user@dev.local · allowlisted/)).toBeVisible();
    expect(screen.getByText(/^Build/)).toBeVisible();
    await userEvent.setup().keyboard("{Escape}");
    expect(btn).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText(/See why each one fits/)).toBeNull();
  });
});
