import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ApiRequestError, type Api } from "./api";
import { debounce } from "./debounce";
import { compactWeights } from "./weights";
import type { ReplayMatch, Subscription, Weights } from "./types";

export const STEER_DEBOUNCE_MS = 150;

export type SaveState = "idle" | "saving" | "saved" | "error";

export interface Steer {
  weights: Weights;
  threshold: number;
  text: string;
  save: SaveState;
  indexVersion: number;
  error: string | null;
  preview: ReplayMatch[] | null;
  previewing: boolean;
  setWeights(w: Weights): void;
  setThreshold(t: number): void;
  setText(t: string): void;
}

/**
 * Local copy of a Subscription's editable fields. Every change is PATCHed after 150 ms of quiet; the
 * latest edit always wins, and the replay preview is refreshed once the PATCH has returned (so the
 * api has written index v(N+1) before we ask it to re-run the archive).
 */
export function useSteer(api: Api, sub: Subscription): Steer {
  const [weights, setW] = useState<Weights>(sub.weights ?? {});
  const [threshold, setT] = useState(sub.threshold);
  const [text, setTx] = useState(sub.text);
  const [save, setSave] = useState<SaveState>("idle");
  const [indexVersion, setIndexVersion] = useState(sub.index_version);
  const [error, setError] = useState<string | null>(null);
  const [preview, setPreview] = useState<ReplayMatch[] | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const seq = useRef(0);

  useEffect(() => {
    setW(sub.weights ?? {});
    setT(sub.threshold);
    setTx(sub.text);
    setIndexVersion(sub.index_version);
    setPreview(null);
  }, [sub.id]); // eslint-disable-line react-hooks/exhaustive-deps

  const patch = useMemo(
    () =>
      debounce(async (b: { text: string; threshold: number; weights: Weights }) => {
        const mine = ++seq.current;
        setSave("saving");
        try {
          const r = await api.patchSubscription(sub.id, { ...b, weights: compactWeights(b.weights) });
          if (mine !== seq.current) return; // a newer edit is already in flight
          setIndexVersion(r.index_version);
          setSave("saved");
          setError(null);
          setPreviewing(true);
          try {
            const rp = await api.replay(sub.id, 7);
            if (mine === seq.current) setPreview(rp.matches);
          } finally {
            if (mine === seq.current) setPreviewing(false);
          }
        } catch (e) {
          if (mine !== seq.current) return;
          setSave("error");
          setError(
            e instanceof ApiRequestError && e.code === "rate_limited"
              ? "Too many changes in a minute. The sandbox allows 10. Wait a moment."
              : e instanceof Error ? e.message : "Could not save",
          );
        }
      }, STEER_DEBOUNCE_MS),
    [api, sub.id],
  );
  useEffect(() => () => patch.cancel(), [patch]);

  const cur = useRef({ weights, threshold, text });
  cur.current = { weights, threshold, text };

  const setWeights = useCallback((w: Weights) => {
    setW(w);
    patch({ ...cur.current, weights: w });
  }, [patch]);
  const setThreshold = useCallback((t: number) => {
    setT(t);
    patch({ ...cur.current, threshold: t });
  }, [patch]);
  const setText = useCallback((t: string) => {
    setTx(t);
    patch({ ...cur.current, text: t });
  }, [patch]);

  return { weights, threshold, text, save, indexVersion, error, preview, previewing, setWeights, setThreshold, setText };
}
