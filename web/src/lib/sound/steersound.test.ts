import { renderHook } from "@testing-library/react";
import { heard, setSoundOn } from "./engine";
import { useSteerSound } from "./useSteerSound";

// Each interaction the Jobs page offers plays a named cue, and none plays when the header toggle is off.
describe("useSteerSound cues", () => {
  const calls = (s: ReturnType<typeof useSteerSound>) => [
    () => s.grab(0), () => s.release(false, 0), () => s.release(true, 0), () => s.added(0), () => s.removed(0),
    () => s.tab(0, 0), () => s.keep(0), () => s.skip(0), () => s.writer(0),
    () => { s.spoke({ a: 0 }, 0); s.spoke({ a: 0.3 }, 0); },
  ];
  it("calls cue() for every handler when sound is on", () => {
    setSoundOn(true);
    const { result } = renderHook(() => useSteerSound());
    for (const f of calls(result.current)) { const n = heard.length; f(); expect(heard.length, String(f)).toBeGreaterThan(n); }
  });
  it("plays nothing when sound is off", () => {
    setSoundOn(false);
    const { result } = renderHook(() => useSteerSound());
    const n = heard.length;
    for (const f of calls(result.current)) f();
    expect(heard.length).toBe(n);
  });
});
