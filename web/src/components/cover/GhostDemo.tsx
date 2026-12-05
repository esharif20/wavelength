// Cover v6: teach by doing. On the first open of a written letter a ghost pointer shows the two gestures once, in
// 4 s: it holds the knob and swings out along a spoke, then drags over two words and a box appears. Nothing is asked
// and nothing changes; any key or press stops it, reduced motion skips it, and it never plays again on this device.
import { useEffect, useState } from "react";

const KEY = "wl.cover.demo";
export const DEMO_MS = 4000;

export function seenDemo() {
  try { return localStorage.getItem(KEY) === "seen"; } catch { return true; }
}
function markSeen() {
  try { localStorage.setItem(KEY, "seen"); } catch { /* this visit only */ }
}

interface Path { knob: { x: number; y: number }; out: { x: number; y: number }; from: { x: number; y: number }; to: { x: number; y: number }; box: DOMRect }

/** Where the ghost goes: the knob's centre, a spoke out from it, and the first two words of the second paragraph. */
function pathOf(root: HTMLElement): Path | null {
  const knob = root.querySelector(".sp-main")?.getBoundingClientRect();
  const text = root.querySelector(".sp-text");
  const node = text?.firstChild;
  if (!knob || !knob.width || !node || node.nodeType !== Node.TEXT_NODE || typeof Range.prototype.getClientRects !== "function") return null;
  const s = node.textContent ?? "";
  const para = s.indexOf("\n\n") >= 0 ? s.indexOf("\n\n") + 2 : 0;
  const m = /\S+\s+\S+/.exec(s.slice(para));
  if (!m) return null;
  const r = document.createRange();
  r.setStart(node, para + m.index);
  r.setEnd(node, para + m.index + m[0].length);
  const box = r.getBoundingClientRect();
  if (!box.width) return null;
  const k = { x: knob.left + knob.width / 2, y: knob.top + knob.height / 2 };
  return { knob: k, out: { x: k.x + 70, y: k.y - 50 }, from: { x: box.left, y: box.top + box.height / 2 }, to: { x: box.right, y: box.top + box.height / 2 }, box };
}

export function GhostDemo({ root, ready }: { root: () => HTMLElement | null; ready: boolean }) {
  const [path, setPath] = useState<Path | null>(null);
  useEffect(() => {
    if (!ready || seenDemo()) return;
    if (matchMedia("(prefers-reduced-motion: reduce)").matches) { markSeen(); return; }
    const stop = () => setPath(null);
    let t = 0, tries = 0;
    // The letter is painted a frame or two after it is ready: look a few times, then give up until a later open.
    const start = () => {
      const el = root();
      const p = el && pathOf(el);
      if (!p) { if (++tries < 6) t = window.setTimeout(start, 250); return; }
      markSeen();
      setPath(p);
      t = window.setTimeout(stop, DEMO_MS);
    };
    t = window.setTimeout(start, 250);
    window.addEventListener("pointerdown", stop, true);
    window.addEventListener("keydown", stop, true);
    return () => { clearTimeout(t); stop(); window.removeEventListener("pointerdown", stop, true); window.removeEventListener("keydown", stop, true); };
  }, [ready, root]);
  if (!path) return null;
  const v = (n: number) => `${Math.round(n)}px`;
  const style = {
    "--kx": v(path.knob.x), "--ky": v(path.knob.y), "--ox": v(path.out.x), "--oy": v(path.out.y),
    "--fx": v(path.from.x), "--fy": v(path.from.y), "--tx": v(path.to.x), "--ty": v(path.to.y),
    "--bx": v(path.box.left - 3), "--by": v(path.box.top - 1), "--bw": v(path.box.width + 6), "--bh": v(path.box.height + 2),
  } as React.CSSProperties;
  return (
    <div className="sp-demo" aria-hidden="true" style={style} data-testid="cover-demo">
      <i className="sp-demo-spoke" />
      <i className="sp-demo-box" />
      <i className="sp-demo-dot" />
    </div>
  );
}
