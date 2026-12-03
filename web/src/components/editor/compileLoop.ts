/**
 * The editor's compile side effect. Typing never waits on it: push() only stores the newest source and
 * restarts a pause timer. When the pause ends, one compile runs; anything typed meanwhile replaces the single
 * queued source, so a slow compile (the latex service runs one at a time per instance) never builds a backlog
 * of stale ones. Results arrive in source order because only one is ever in flight.
 */
export type LoopState = "idle" | "waiting" | "compiling";

export interface CompileLoop {
  /** A new source: compile it after the pause, unless a newer one arrives first. A function is read only
   *  when the pause ends, so a keystroke never pays for flattening the document. */
  push(tex: string | (() => string)): void;
  /** Compile now, without the pause (opening the editor, restoring a version). */
  now(tex: string): void;
  dispose(): void;
}

export interface LoopOptions<R> {
  compile(tex: string, signal: AbortSignal): Promise<R>;
  onResult(r: R, tex: string): void;
  onError(e: unknown, tex: string): void;
  onState?(s: LoopState): void;
  delay?: number;
}

export function createCompileLoop<R>(o: LoopOptions<R>): CompileLoop {
  const delay = o.delay ?? 500;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let queued: string | (() => string) | null = null;
  let inflight: AbortController | null = null;
  let inflightTex: string | null = null;
  // The last source that compiled: typing back to it (undo) needs no compile.
  let done: string | null = null;
  let dead = false;
  let state: LoopState = "idle";
  const set = (s: LoopState) => { if (s !== state) { state = s; o.onState?.(s); } };

  const start = () => {
    if (dead || inflight || queued === null) return;
    const tex = typeof queued === "function" ? queued() : queued;
    queued = null;
    if (tex === done) { set("idle"); return; }
    const ac = new AbortController();
    inflight = ac;
    inflightTex = tex;
    set("compiling");
    o.compile(tex, ac.signal).then(
      (r) => { if (!ac.signal.aborted) { done = tex; o.onResult(r, tex); } },
      (e) => { if (!ac.signal.aborted) { done = null; o.onError(e, tex); } },
    ).finally(() => {
      if (inflight !== ac) return;
      inflight = null;
      inflightTex = null;
      if (dead) return;
      if (queued !== null && timer === undefined) start();
      else set(timer === undefined ? "idle" : "waiting");
    });
  };

  return {
    push(tex) {
      if (dead) return;
      clearTimeout(timer);
      queued = tex;
      // Back to what is compiling or already shown: nothing to do once that lands.
      if (typeof tex === "string" && ((inflight && tex === inflightTex) || (!inflight && tex === done))) { queued = null; timer = undefined; if (!inflight) set("idle"); return; }
      set(inflight ? "compiling" : "waiting");
      timer = setTimeout(() => { timer = undefined; start(); }, delay);
    },
    now(tex) {
      if (dead) return;
      clearTimeout(timer);
      timer = undefined;
      queued = tex;
      if (!inflight && tex === done) done = null; // an explicit now() always compiles
      start();
    },
    dispose() {
      dead = true;
      clearTimeout(timer);
      inflight?.abort();
      inflight = null;
    },
  };
}
