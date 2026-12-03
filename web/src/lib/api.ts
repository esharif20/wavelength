import { config } from "./config";
import type {
  ApiError, Concept, Delivery, Faults, LabMode, ReplayMatch, Run, Subscription, Weights,
} from "./types";

/** Who is calling. Exactly one of these is set once the app knows the visitor. */
export interface Identity {
  /** Firebase ID token (AUTH_MODE=firebase). */
  idToken?: string;
  /** Dev user id (AUTH_MODE=dev). */
  devUser?: string;
  /** Sandbox token from POST /sandbox. */
  sandboxToken?: string;
}

/** Starting interest for sandbox visitors; they steer it from here. */
export const SANDBOX_TEXT = "Efficient inference for small language models";

export class ApiRequestError extends Error {
  constructor(public status: number, public code: ApiError["code"] | "network", message: string) {
    super(message);
  }
}

export function authHeaders(id: Identity): Record<string, string> {
  const h: Record<string, string> = {};
  if (id.idToken) h["Authorization"] = `Bearer ${id.idToken}`;
  if (id.devUser) h["X-Dev-User"] = id.devUser;
  if (id.sandboxToken) h["X-Sandbox-Token"] = id.sandboxToken;
  return h;
}

export interface Api {
  wake(): Promise<void>;
  concepts(): Promise<Concept[]>;
  listSubscriptions(): Promise<Subscription[]>;
  createSubscription(b: { text: string; threshold?: number; weights?: Weights }): Promise<Subscription>;
  patchSubscription(
    id: string,
    b: { text?: string; threshold?: number; weights?: Weights },
  ): Promise<{ subscription: Subscription; index_version: number }>;
  replay(id: string, days: number): Promise<{ matches: ReplayMatch[] }>;
  deliveries(id: string, limit?: number): Promise<Delivery[]>;
  feedback(deliveryId: string, value: 1 | -1 | 0): Promise<void>;
  sandbox(): Promise<{ subscription: Subscription; token: string }>;
  startRun(b: {
    mode: LabMode; k?: number; rate_per_s: number; count: number; faults?: Faults;
  }): Promise<Run>;
  listRuns(): Promise<Run[]>;
  getRun(id: string): Promise<Run>;
}

export type Call = <T>(method: string, path: string, body?: unknown) => Promise<T>;

/** One authenticated JSON request; errors become ApiRequestError with the contract's code. Shared by every client. */
export function makeCall(getIdentity: () => Identity | Promise<Identity>, base = config.apiUrl): Call {
  return async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
    const identity = await getIdentity();
    let res: Response;
    try {
      res = await fetch(base + path, {
        method,
        // A Blob (an uploaded file) goes as its bytes; anything else as JSON.
        headers: {
          ...(body instanceof Blob ? { "Content-Type": "application/octet-stream" } : body !== undefined ? { "Content-Type": "application/json" } : {}),
          ...authHeaders(identity),
        },
        body: body instanceof Blob ? body : body !== undefined ? JSON.stringify(body) : undefined,
      });
    } catch (e) {
      throw new ApiRequestError(0, "network", e instanceof Error ? e.message : "network error");
    }
    if (res.status === 204) return undefined as T;
    if (!res.ok) {
      let err: Partial<ApiError> = {};
      try { err = await res.json(); } catch { /* non-JSON error body */ }
      throw new ApiRequestError(res.status, err.code ?? "invalid", err.message ?? res.statusText);
    }
    return (await res.json()) as T;
  };
}

/** An authorised GET whose body is read as a stream (SSE over fetch: EventSource can't send Authorization). */
/** Opens an SSE stream: GET, or POST with `json` as the body (anything private stays out of the URL). */
export type OpenStream = (path: string, signal: AbortSignal, json?: unknown) => Promise<ReadableStream<Uint8Array>>;
export function makeStream(getIdentity: () => Identity | Promise<Identity>, base = config.apiUrl): OpenStream {
  return async (path, signal, json) => {
    const identity = await getIdentity();
    let res: Response;
    try {
      res = await fetch(base + path, json === undefined
        ? { headers: { Accept: "text/event-stream", ...authHeaders(identity) }, signal }
        : { method: "POST", headers: { Accept: "text/event-stream", "Content-Type": "application/json", ...authHeaders(identity) }, body: JSON.stringify(json), signal });
    } catch (e) {
      if (signal.aborted) throw e;
      throw new ApiRequestError(0, "network", e instanceof Error ? e.message : "network error");
    }
    if (!res.ok || !res.body) {
      let err: Partial<ApiError> = {};
      try { err = await res.json(); } catch { /* non-JSON error body */ }
      throw new ApiRequestError(res.status, err.code ?? "invalid", err.message ?? res.statusText);
    }
    return res.body;
  };
}

export function createApi(getIdentity: () => Identity | Promise<Identity>, base = config.apiUrl): Api {
  const call = makeCall(getIdentity, base);

  return {
    wake: () => call("POST", "/wake"),
    concepts: () => call("GET", "/concepts"),
    listSubscriptions: () => call("GET", "/subscriptions"),
    createSubscription: (b) => call("POST", "/subscriptions", b),
    patchSubscription: (id, b) => call("PATCH", `/subscriptions/${encodeURIComponent(id)}`, b),
    replay: (id, days) => call("POST", `/subscriptions/${encodeURIComponent(id)}/replay?days=${days}`),
    deliveries: (id, limit = 50) =>
      call("GET", `/subscriptions/${encodeURIComponent(id)}/deliveries?limit=${limit}`),
    feedback: (did, value) => call("POST", `/deliveries/${encodeURIComponent(did)}/feedback`, { value }),
    // The api requires a JSON body with the subscription text.
    sandbox: () => call("POST", "/sandbox", { text: SANDBOX_TEXT }),
    startRun: (b) => call("POST", "/lab/runs", b),
    listRuns: () => call("GET", "/lab/runs"),
    getRun: (id) => call("GET", `/lab/runs/${encodeURIComponent(id)}`),
  };
}
