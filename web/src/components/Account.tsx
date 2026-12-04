import { BUILD_SHA } from "../lib/buildcheck";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useSession } from "../lib/session";
import { config } from "../lib/config";
import type { Subscription } from "../lib/types";

export function AccountBar() {
  const { role, user, signIn, signOut, notAllowlisted } = useSession();
  if (role === "loading") return <span className="t-meta">Checking sign-in</span>;
  if (!user) {
    return (
      <button type="button" onClick={() => void signIn()} className="btn t-tab">
        Sign in with Google
      </button>
    );
  }
  const who = user.email ?? user.uid;
  const status = role === "owner" ? "allowlisted" : notAllowlisted ? "not on the allowlist, sandbox only" : "sandbox";
  return <AccountMenu who={who} status={status} onSignOut={config.authMode === "firebase" ? () => void signOut() : undefined} />;
}

/** One round button with the account's initial; the address, its access and the build sit behind it (final-4 N9:
 *  "dev-user@dev.local · allowlisted · 15816fc" was inline in the header at every width from 1512 up). */
function AccountMenu({ who, status, onSignOut }: { who: string; status: string; onSignOut?: () => void }) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const esc = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    const away = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("keydown", esc);
    document.addEventListener("pointerdown", away);
    return () => { document.removeEventListener("keydown", esc); document.removeEventListener("pointerdown", away); };
  }, [open]);
  return (
    <div ref={box} className="relative">
      <button type="button" className="acct-btn t-tab" aria-label={`Account: ${who}`} aria-expanded={open} aria-controls="acct-menu" onClick={() => setOpen((o) => !o)}>
        {who.slice(0, 1).toUpperCase()}
      </button>
      {/* Mounted while closed too (hidden), so the address and its access stay in the page for tests and find. */}
      <div id="acct-menu" className="acct-pop" hidden={!open}>
        <p className="t-meta m-0">{who} · {status}</p>
        <p className="t-meta m-0">Build <span className="t-data">{BUILD_SHA}</span></p>
        {onSignOut && <button type="button" onClick={onSignOut} className="btn ghost t-tab self-start">Sign out</button>}
      </div>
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
  if (active.kind === "loading") return <p className="t-meta">Loading.</p>;
  if (active.kind === "none" && active.reason === "owner-empty") {
    return (
      <form
        className="panel m-auto max-w-xl gap-3 p-6"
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
        <h2 className="t-panel">What do you want to hear about?</h2>
        <label htmlFor="new-sub" className="t-meta">Describe it in a sentence</label>
        <textarea id="new-sub" rows={3} required value={text} onChange={(e) => setText(e.target.value)} className="field t-body" />
        <button type="submit" disabled={!text.trim()} className="btn primary t-tab self-start">Create subscription</button>
        {err && <p className="text-fault" role="alert">{err}</p>}
      </form>
    );
  }
  return (
    <div className="panel m-auto max-w-xl gap-3 p-6">
      <h2 className="t-panel">Try it without an account</h2>
      <p className="t-body m-0">
        The sandbox gives you one unsaved Subscription for an hour, the live Feed, and the recorded Lab runs.
        {notAllowlisted && " Your Google account is not on the allowlist, so saved Subscriptions and the Lab are off."}
      </p>
      <button type="button" onClick={() => void startSandbox()} className="btn primary t-tab">Start a sandbox</button>
      {!user && (
        <button type="button" onClick={() => void signIn()} className="btn ghost t-tab ml-2">I have an account</button>
      )}
      {sandboxError && <p className="text-fault" role="alert">{sandboxError}</p>}
    </div>
  );
}
