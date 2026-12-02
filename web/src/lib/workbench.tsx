import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { deliveryItems, scoreDemo, useDemo, type DemoData, type FeedItem } from "./demo";
import { useConcepts, useDeliveries, type LoadState } from "./hooks";
import { useSession } from "./session";
import { useSteer, type SaveState } from "./steer";
import type { Concept, Subscription, Weights } from "./types";

/**
 * Everything the Steer, Inspect and Briefing views share: one Subscription being steered and the items it
 * selects. Demo mode re-scores real Events in the browser from exported dot products; live mode PATCHes the
 * Subscription and shows deliveries, then the replay preview once the api returns it.
 */
export interface Workbench {
  mode: "demo" | "live";
  sub: Subscription;
  concepts: Concept[];
  conceptsState: LoadState;
  text: string;
  threshold: number;
  weights: Weights;
  setText(t: string): void;
  setThreshold(t: number): void;
  setWeights(w: Weights): void;
  undo(): void;
  canUndo: boolean;
  resetWeights(): void;
  save: SaveState;
  saveError: string | null;
  indexVersion: number;
  /** Best first. Demo: the whole 7-day pool (above and below the bar). Live: deliveries or the replay preview. */
  items: FeedItem[];
  itemsState: LoadState;
  /** client: re-sorted in the browser on every change. server: replay preview after each save. */
  rescoring: "client" | "server";
  previewing: boolean;
  windowLabel: string;
  recordedAt?: string;
}

const Ctx = createContext<Workbench | null>(null);
export const useWorkbench = (): Workbench => {
  const w = useContext(Ctx);
  if (!w) throw new Error("useWorkbench outside a workbench provider");
  return w;
};

function useHistory(initial: Weights) {
  const stack = useRef<Weights[]>([]);
  const [, bump] = useState(0);
  const last = useRef(0);
  // One undo step per gesture: changes less than 500 ms apart (a drag, held arrow keys) coalesce.
  const push = useCallback((w: Weights) => {
    const now = Date.now();
    if (now - last.current > 500) { stack.current = [...stack.current.slice(-49), w]; bump((x) => x + 1); }
    last.current = now;
  }, []);
  const pop = useCallback(() => { const w = stack.current.pop(); bump((x) => x + 1); return w; }, []);
  return { push, pop, size: stack.current.length, initial };
}

export function LiveWorkbench({ sub, children }: { sub: Subscription; children: ReactNode }) {
  const { api } = useSession();
  const { concepts, state: conceptsState } = useConcepts();
  const steer = useSteer(api, sub);
  const { deliveries, state } = useDeliveries(sub.id);
  const hist = useHistory(sub.weights ?? {});
  const items = useMemo<FeedItem[]>(() => {
    if (steer.preview) {
      return steer.preview.map((m, i) => ({
        id: `replay-${i}-${m.event.url}`, event: m.event, score: m.score, threshold: steer.threshold,
        contributions: m.contributions, above: m.score >= steer.threshold,
      }));
    }
    return deliveryItems(deliveries).sort((a, b) => b.score - a.score);
  }, [steer.preview, steer.threshold, deliveries]);
  const setWeights = useCallback((w: Weights) => { hist.push(steer.weights); steer.setWeights(w); }, [hist, steer]);
  const value: Workbench = {
    mode: "live", sub, concepts, conceptsState,
    text: steer.text, threshold: steer.threshold, weights: steer.weights,
    setText: steer.setText, setThreshold: steer.setThreshold, setWeights,
    undo: () => { const w = hist.pop(); if (w) steer.setWeights(w); }, canUndo: hist.size > 0,
    resetWeights: () => setWeights(sub.weights ?? {}),
    save: steer.save, saveError: steer.error, indexVersion: steer.indexVersion,
    items, itemsState: state, rescoring: "server", previewing: steer.previewing,
    windowLabel: steer.preview ? "last 7 days" : "delivered",
  };
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function DemoWorkbench({ children, fallback }: { children: ReactNode; fallback: ReactNode }) {
  const { data, state } = useDemo(true);
  if (state === "error") return <>{fallback}</>;
  // One tree while loading and after, so nothing the visitor is pressing is remounted under them.
  return <DemoReady data={data}>{children}</DemoReady>;
}

function DemoReady({ data, children }: { data: DemoData | null; children: ReactNode }) {
  const [weights, setW] = useState<Weights>({});
  const [threshold, setThreshold] = useState(0.6);
  const [text, setText] = useState("");
  const hist = useHistory({});
  useEffect(() => {
    if (!data) return;
    setW(data.subscription.weights);
    setThreshold(data.subscription.threshold);
    setText(data.subscription.text);
  }, [data]);
  const items = useMemo(() => (data ? scoreDemo(data, weights, threshold) : []), [data, weights, threshold]);
  const setWeights = useCallback((w: Weights) => { hist.push(weights); setW(w); }, [hist, weights]);
  if (!data) return <Ctx.Provider value={loadingBench()}>{children}</Ctx.Provider>;
  const value: Workbench = {
    mode: "demo", sub: data.subscription, concepts: data.concepts, conceptsState: "ready",
    text, threshold, weights, setText, setThreshold, setWeights,
    undo: () => { const w = hist.pop(); if (w) setW(w); }, canUndo: hist.size > 0,
    resetWeights: () => setWeights(data.subscription.weights),
    save: "idle", saveError: null, indexVersion: data.subscription.index_version,
    items, itemsState: "ready", rescoring: "client", previewing: false,
    windowLabel: `last ${data.window_days} days`, recordedAt: data.recorded_at,
  };
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

const noop = () => {};
function loadingBench(): Workbench {
  const sub: Subscription = { id: "demo", owner_uid: "demo", text: "", threshold: 0.6, weights: {}, index_version: 0, created_at: "", updated_at: "" };
  return {
    mode: "demo", sub, concepts: [], conceptsState: "loading", text: "", threshold: 0.6, weights: {},
    setText: noop, setThreshold: noop, setWeights: noop, undo: noop, canUndo: false, resetWeights: noop,
    save: "idle", saveError: null, indexVersion: 0, items: [], itemsState: "loading", rescoring: "client", previewing: false,
    windowLabel: "last 7 days",
  };
}
