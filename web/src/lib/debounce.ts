/** Trailing debounce. `flush` runs a pending call now; `cancel` drops it. */
export function debounce<A extends unknown[]>(fn: (...a: A) => void, ms: number) {
  let t: ReturnType<typeof setTimeout> | undefined;
  let pending: A | undefined;
  const run = () => {
    t = undefined;
    const a = pending;
    pending = undefined;
    if (a) fn(...a);
  };
  const d = (...a: A) => {
    pending = a;
    if (t) clearTimeout(t);
    t = setTimeout(run, ms);
  };
  d.flush = () => {
    if (t) clearTimeout(t);
    run();
  };
  d.cancel = () => {
    if (t) clearTimeout(t);
    t = undefined;
    pending = undefined;
  };
  return d;
}
