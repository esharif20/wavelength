import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createApi, makeCall, makeStream, ApiRequestError, type Api, type Identity } from "./api";
import { createJobsApi, type JobsApi } from "./jobsapi";
import { createEditorApi } from "../components/editor/client";
import { config } from "./config";
import type { AuthAdapter, AuthUser } from "./auth";
import type { LiveSource } from "./feed";
import type { Subscription } from "./types";

/**
 * owner: signed in and allowlisted. Saved subscriptions, Lab, fault injection.
 * sandbox: everyone else. One unsaved subscription, the live feed, recorded runs.
 */
export type Role = "loading" | "owner" | "public";

export interface Sandbox {
  token: string;
  subscription: Subscription;
  /** ms epoch when the browser stored it; the server expires it after 1 h. */
  savedAt?: number;
}

const SANDBOX_TTL_MS = 60 * 60 * 1000;

export interface Session {
  role: Role;
  user: AuthUser | null;
  /** Signed in with Google but not on the allowlist. */
  notAllowlisted: boolean;
  sandbox: Sandbox | null;
  sandboxError: string | null;
  api: Api;
  /** Job Radar REST client (M5 contract). */
  jobsApi: JobsApi;
  live: LiveSource;
  signIn(): Promise<void>;
  signOut(): Promise<void>;
  startSandbox(): Promise<void>;
  /** Query string for the briefing WebSocket: the owner's identity, or "" for sandbox visitors. */
  wsQuery(): Promise<string>;
}

const Ctx = createContext<Session | null>(null);
export const useSession = (): Session => {
  const s = useContext(Ctx);
  if (!s) throw new Error("useSession outside SessionProvider");
  return s;
};

const SANDBOX_KEY = "wl-sandbox";

function loadSandbox(): Sandbox | null {
  try {
    const raw = sessionStorage.getItem(SANDBOX_KEY);
    const s = raw ? (JSON.parse(raw) as Sandbox) : null;
    return s && s.savedAt && Date.now() - s.savedAt < SANDBOX_TTL_MS ? s : null;
  } catch {
    return null;
  }
}

export function SessionProvider({
  auth, live, children,
}: { auth: AuthAdapter; live: LiveSource; children: ReactNode }) {
  const [user, setUser] = useState<AuthUser | null | undefined>(undefined);
  const [owner, setOwner] = useState<boolean | undefined>(undefined);
  const [sandbox, setSandbox] = useState<Sandbox | null>(loadSandbox);
  const [sandboxError, setSandboxError] = useState<string | null>(null);
  const sandboxRef = useRef(sandbox);
  sandboxRef.current = sandbox;
  const ownerRef = useRef(owner);
  ownerRef.current = owner;

  const identity = useMemo(
    () =>
      async (): Promise<Identity> => {
        // Owner calls carry the user's credential; otherwise only the sandbox token goes out.
        if (ownerRef.current === false || !userRef.current) {
          return sandboxRef.current ? { sandboxToken: sandboxRef.current.token } : {};
        }
        return config.authMode === "dev"
          ? { devUser: userRef.current.uid }
          : { idToken: await auth.idToken() };
      },
    [auth],
  );
  const api = useMemo(() => createApi(identity), [identity]);
  // Job Radar endpoints share the same identity; they are owner-only on the server.
  const jobsApi = useMemo(() => ({ ...createJobsApi(makeCall(identity), makeStream(identity), config.apiUrl), cvEditor: createEditorApi(identity, config.apiUrl) }), [identity]);
  const userRef = useRef<AuthUser | null>(null);
  userRef.current = user ?? null;

  useEffect(() => auth.onChange(setUser), [auth]);

  // The allowlist lives server-side (users/{uid}.allowlisted); probe an owner route rather than duplicating the rule.
  useEffect(() => {
    if (user === undefined) return;
    if (!user) {
      setOwner(false);
      return;
    }
    let cancelled = false;
    setOwner(undefined);
    // The ref follows state only on the next render; reset it now so this probe carries the user's credential,
    // not the signed-out view's (a sign-in from the public view otherwise got 401 and stayed on the sample).
    ownerRef.current = undefined;
    api
      .listSubscriptions()
      .then(() => !cancelled && setOwner(true))
      // 401/403 means not allowlisted. Any other failure also leaves the visitor in the public view, the safe side.
      .catch(() => !cancelled && setOwner(false));
    return () => {
      cancelled = true;
    };
  }, [user, api]);

  const startSandbox = useCallback(async () => {
    setSandboxError(null);
    try {
      const s = await api.sandbox();
      const next = { token: s.token, subscription: s.subscription, savedAt: Date.now() };
      sessionStorage.setItem(SANDBOX_KEY, JSON.stringify(next));
      setSandbox(next);
    } catch (e) {
      setSandboxError(
        e instanceof ApiRequestError && e.code === "rate_limited"
          ? "Only one sandbox per address every 10 minutes. Try again shortly."
          : "Could not start a sandbox.",
      );
    }
  }, [api]);

  const wsQuery = useCallback(async (): Promise<string> => {
    const u = userRef.current;
    if (!u || ownerRef.current !== true) return "";
    if (config.authMode === "dev") return new URLSearchParams({ dev_user: u.uid }).toString();
    const token = await auth.idToken();
    return token ? new URLSearchParams({ token }).toString() : "";
  }, [auth]);

  const session: Session = {
    role: user === undefined || (user && owner === undefined) ? "loading" : owner ? "owner" : "public",
    user: user ?? null,
    notAllowlisted: !!user && owner === false && config.authMode === "firebase",
    sandbox,
    sandboxError,
    api,
    jobsApi,
    live,
    signIn: () => auth.signIn(),
    signOut: async () => {
      sessionStorage.removeItem(SANDBOX_KEY);
      setSandbox(null);
      await auth.signOut();
    },
    startSandbox,
    wsQuery,
  };
  return <Ctx.Provider value={session}>{children}</Ctx.Provider>;
}
