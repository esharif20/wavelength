import { useCallback, useEffect, useMemo, useReducer, useRef } from "react";
import { config } from "./config";
import { debounce } from "./debounce";
import { compactWeights } from "./weights";
import type { Weights } from "./types";

/** server -> client frames (plan: Briefing WebSocket). */
export type ServerFrame =
  | { type: "token"; text: string; i: number }
  | { type: "weights_applied"; at_token: number }
  | { type: "done"; tokens: number; tok_per_s: number }
  | { type: "budget"; remaining_s: number }
  | { type: "error"; code: string; message: string; text?: string };

export interface Marker {
  /** First token index generated under the new weights. */
  atToken: number;
  weights: Weights;
}

export interface BriefingState {
  status: "idle" | "connecting" | "streaming" | "done" | "error";
  tokens: string[];
  markers: Marker[];
  /** Weights sent but not yet confirmed by weights_applied, oldest first. */
  pending: Weights[];
  tokPerS: number | null;
  budgetRemainingS: number | null;
  error: { code: string; message: string } | null;
  /** Last cached briefing the server sends with budget_exhausted. */
  cachedText: string | null;
}

export const initialBriefing: BriefingState = {
  status: "idle", tokens: [], markers: [], pending: [], tokPerS: null, budgetRemainingS: null, error: null, cachedText: null,
};

export type Action = { type: "connect" } | { type: "sent_weights"; weights: Weights } | { type: "frame"; frame: ServerFrame } | { type: "closed" };

export function briefingReducer(s: BriefingState, a: Action): BriefingState {
  switch (a.type) {
    case "connect":
      return { ...initialBriefing, status: "connecting", budgetRemainingS: s.budgetRemainingS };
    case "sent_weights":
      return { ...s, pending: [...s.pending, a.weights] };
    case "closed":
      return s.status === "streaming" || s.status === "connecting" ? { ...s, status: s.error ? "error" : "done" } : s;
    case "frame": {
      const f = a.frame;
      switch (f.type) {
        case "token": {
          // Tokens carry their index; a duplicate or out-of-order index overwrites rather than appends.
          const tokens = s.tokens.slice();
          tokens[f.i] = f.text;
          return { ...s, status: "streaming", tokens };
        }
        case "weights_applied": {
          const [w, ...rest] = s.pending;
          return { ...s, pending: rest, markers: [...s.markers, { atToken: f.at_token, weights: w ?? {} }] };
        }
        case "done":
          return { ...s, status: "done", tokPerS: f.tok_per_s };
        case "budget":
          return { ...s, budgetRemainingS: f.remaining_s };
        case "error":
          return { ...s, status: "error", error: { code: f.code, message: f.message }, cachedText: f.code === "budget_exhausted" ? (f.text ?? null) : s.cachedText };
      }
    }
  }
}

/** Text split at the points where the weights changed, so the UI can mark each switch. */
export function segments(tokens: string[], markers: Marker[]): { text: string; marker?: Marker }[] {
  const sorted = [...markers].sort((a, b) => a.atToken - b.atToken);
  const out: { text: string; marker?: Marker }[] = [];
  let from = 0;
  let marker: Marker | undefined;
  for (const m of sorted) {
    const at = Math.min(m.atToken, tokens.length);
    if (at > from || marker) out.push({ text: tokens.slice(from, at).join(""), marker });
    from = Math.max(from, at);
    marker = m;
  }
  out.push({ text: tokens.slice(from).join(""), marker });
  return out.filter((s) => s.text !== "" || s.marker);
}

export interface BriefingSocket {
  send(data: string): void;
  close(): void;
  onopen: ((e: unknown) => void) | null;
  onmessage: ((e: { data: string }) => void) | null;
  onclose: ((e: unknown) => void) | null;
  onerror: ((e: unknown) => void) | null;
  readyState: number;
}
export type SocketFactory = (url: string) => BriefingSocket;
const OPEN = 1;
const defaultFactory: SocketFactory = (url) => new WebSocket(url) as unknown as BriefingSocket;

export const WEIGHTS_DEBOUNCE_MS = 150;

/** Browsers cannot set headers on a WebSocket, so identity travels as query parameters (?dev_user= or ?token=). */
export function withQuery(url: string, query: string): string {
  return query ? url + (url.includes("?") ? "&" : "?") + query : url;
}

export function useBriefing(
  subId: string | undefined,
  factory: SocketFactory = defaultFactory,
  url = config.briefingWs,
  /** Query string that identifies the viewer, without the leading "?"; empty for sandbox visitors. */
  authQuery?: () => Promise<string>,
) {
  const [state, dispatch] = useReducer(briefingReducer, initialBriefing);
  const sock = useRef<BriefingSocket | null>(null);
  /** Bumped by every start and stop, so a start that is still fetching its token can tell it was superseded. */
  const attempt = useRef(0);

  const stop = useCallback(() => {
    attempt.current++;
    const s = sock.current;
    if (!s) {
      dispatch({ type: "closed" });
      return;
    }
    if (s.readyState === OPEN) s.send(JSON.stringify({ type: "stop" }));
    s.close();
    sock.current = null;
    dispatch({ type: "closed" });
  }, [dispatch]);

  const start = useCallback(async (weights: Weights, maxTokens = 300) => {
    if (!subId) return;
    const mine = ++attempt.current;
    sock.current?.close();
    dispatch({ type: "connect" });
    const query = authQuery ? await authQuery().catch(() => "") : "";
    if (mine !== attempt.current) return;
    const s = factory(withQuery(url, query));
    sock.current = s;
    s.onopen = () => s.send(JSON.stringify({ type: "start", sub_id: subId, weights: compactWeights(weights), max_tokens: maxTokens }));
    s.onmessage = (e) => {
      try { dispatch({ type: "frame", frame: JSON.parse(e.data) as ServerFrame }); } catch { /* ignore a malformed frame */ }
    };
    s.onerror = () => dispatch({ type: "frame", frame: { type: "error", code: "connection", message: "Could not reach the briefing service." } });
    s.onclose = () => { if (sock.current === s) sock.current = null; dispatch({ type: "closed" }); };
  }, [subId, factory, url, authQuery, dispatch]);

  // Spider drags arrive faster than tokens; only the latest weights matter, so coalesce them.
  const send = useMemo(() => debounce((weights: Weights) => {
    const s = sock.current;
    if (!s || s.readyState !== OPEN) return;
    const w = compactWeights(weights);
    s.send(JSON.stringify({ type: "weights", weights: w }));
    dispatch({ type: "sent_weights", weights: w });
  }, WEIGHTS_DEBOUNCE_MS), [dispatch]);

  useEffect(() => () => { attempt.current++; send.cancel(); sock.current?.close(); }, [send]);
  return { state, start, stop, setWeights: send };
}
