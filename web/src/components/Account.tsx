import { useEffect, useState, type ReactNode } from "react";
import { useSession } from "../lib/session";
import { config } from "../lib/config";
import type { Subscription } from "../lib/types";

export function AccountBar() {
  const { role, user, signIn, signOut, notAllowlisted } = useSession();
  if (role === "loading") return <span className="text-sm text-soft">Checking sign-in</span>;
  if (!user) {
    return (
      <button type="button" onClick={() => void signIn()} className="border border-ink bg-transparent px-3 py-1.5 text-sm text-ink hover:bg-ink hover:text-on-match">
        Sign in with Google
      </button>
    );
  }
  return (
    <div className="flex items-center gap-3 text-sm">
      <span className="text-soft">
        {user.email ?? user.uid} · {role === "owner" ? "allowlisted" : notAllowlisted ? "not on the allowlist, sandbox only" : "sandbox"}
      </span>
      {config.authMode === "firebase" && (
        <button type="button" onClick={() => void signOut()} className="border-0 bg-transparent text-soft underline hover:text-ink">Sign out</button>
      )}
    </div>
  );
}

export type Active =
  | { kind: "loading" }
  | { kind: "none"; reason: "owner-empty" | "public-no-sandbox" }
  | { kind: "ready"; sub: Subscription };

/** Owner: first saved Subscription. Public: the ephemeral sandbox Subscription. */
export function useActiveSubscription(): Active & { reload(): void } {
  const { role, api, sandbox } = useSession();
  const [subs, setSubs] = useState<Subscription[] | null>(null);
  const [n, setN] = useState(0);
  useEffect(() => {
    if (role !== "owner") return;
    let off = false;
    api.listSubscriptions().then((s) => !off && setSubs(s)).catch(() => !off && setSubs([]));
    return () => { off = true; };
  }, [role, api, n]);

  const reload = () => setN((x) => x + 1);
  if (role === "loading") return { kind: "loading", reload };
  if (role === "public") {
    return sandbox ? { kind: "ready", sub: sandbox.subscription, reload } : { kind: "none", reason: "public-no-sandbox", reload };
  }
  if (subs === null) return { kind: "loading", reload };
  return subs[0] ? { kind: "ready", sub: subs[0], reload } : { kind: "none", reason: "owner-empty", reload };
}

export function Onboarding({ active }: { active: Active & { reload(): void } }): ReactNode {
  const { api, startSandbox, sandboxError, user, signIn, notAllowlisted } = useSession();
  const [text, setText] = useState("");
  const [err, setErr] = useState<string | null>(null);
  if (active.kind === "loading") return <p className="text-soft">Loading.</p>;
  if (active.kind === "none" && active.reason === "owner-empty") {
    return (
      <form
        className="max-w-xl bg-panel p-6"
        onSubmit={async (e) => {
          e.preventDefault();
          try {
            await api.createSubscription({ text });
            active.reload();
          } catch (x) {
            setErr(x instanceof Error ? x.message : "Could not create the Subscription");
          }
        }}
      >
        <h2 className="m-0 mb-2 text-lg font-semibold">What do you want to hear about?</h2>
        <label htmlFor="new-sub" className="text-sm text-soft">Describe it in a sentence</label>
        <textarea id="new-sub" rows={3} required value={text} onChange={(e) => setText(e.target.value)} className="mt-1 block w-full border-0 bg-sunken p-2 text-base text-ink" />
        <button type="submit" disabled={!text.trim()} className="mt-3 border-0 bg-match-strong px-4 py-2 text-sm font-semibold text-on-match disabled:opacity-50">Create subscription</button>
        {err && <p className="text-fault" role="alert">{err}</p>}
      </form>
    );
  }
  return (
    <div className="max-w-xl bg-panel p-6">
      <h2 className="m-0 mb-2 text-lg font-semibold">Try it without an account</h2>
      <p className="mt-0 text-soft">
        The sandbox gives you one unsaved Subscription for an hour, the live Feed, and the recorded Lab runs.
        {notAllowlisted && " Your Google account is not on the allowlist, so saved Subscriptions and the Lab are off."}
      </p>
      <button type="button" onClick={() => void startSandbox()} className="border-0 bg-match-strong px-4 py-2 text-sm font-semibold text-on-match">Start a sandbox</button>
      {!user && (
        <button type="button" onClick={() => void signIn()} className="ml-3 border-0 bg-transparent text-sm text-soft underline">I have an account</button>
      )}
      {sandboxError && <p className="text-fault" role="alert">{sandboxError}</p>}
    </div>
  );
}
