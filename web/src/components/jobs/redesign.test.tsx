import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, renderHook, screen } from "@testing-library/react";
import { heard, setSoundOn } from "../../lib/sound/engine";
import { useSteerSound } from "../../lib/sound/useSteerSound";
import { Dial } from "./Dial";
import { KeysSheet, useJobKeys } from "./JobKeys";
import { Expand } from "./WhyJob";

// Jobs redesign (.tsf/briefs/jobs-redesign.md): sounds through one hook, gated by the toggle; keys; folds.
describe("useSteerSound", () => {
  beforeEach(() => { heard.length = 0; });
  afterEach(() => setSoundOn(false));

  it("ticks as a spoke crosses each 0.05, and is silent with the toggle off", () => {
    setSoundOn(true);
    const { result } = renderHook(() => useSteerSound());
    result.current.grab(0);
    result.current.spoke({ a: 0.1 }, 0);
    result.current.spoke({ a: 0.12 }, 0);
    result.current.spoke({ a: 0.21 }, 0);
    result.current.spoke({ a: 0.26 }, 0);
    result.current.release(true, 0);
    expect(heard).toEqual(["grab", "step", "step", "release", "ladderReady"]);
    for (const f of [() => result.current.tab(1, 0), () => result.current.keep(0), () => result.current.skip(0), () => result.current.writer(0), () => result.current.added(0), () => result.current.removed(0)]) f();
    expect(heard.slice(5)).toEqual(["sector", "ladderReady", "remove", "spawn", "spawn", "remove"]);
    setSoundOn(false);
    heard.length = 0;
    result.current.spoke({ a: 0.5 }, 0);
    result.current.tab(0, 0);
    expect(heard).toEqual([]);
  });

  it("a Dial's keyboard step sounds as a pointer crossing does", () => {
    setSoundOn(true);
    const onChange = vi.fn();
    render(<Dial id="d" label="Stretch" value={0.2} onChange={onChange} left="a" right="b" valueText="x" />);
    fireEvent.keyDown(screen.getByRole("slider", { name: "Stretch" }), { key: "End" });
    expect(heard).toContain("step");
  });
});

function Keys({ on }: { on: { select: string[]; tab: number[]; keys: number } }) {
  useJobKeys({ off: false, ids: ["a", "b", "c"], current: "b", onSelect: (id) => on.select.push(id), onTab: (n) => on.tab.push(n), onKeys: () => { on.keys += 1; } });
  return <input aria-label="field" />;
}

describe("Jobs keys", () => {
  it("J/K move through the list, 1/2/3 pick the stage, ? opens the sheet, and a text field keeps its keys", () => {
    const on = { select: [] as string[], tab: [] as number[], keys: 0 };
    render(<Keys on={on} />);
    for (const key of ["j", "k", "1", "3", "?"]) fireEvent.keyDown(window, { key });
    expect(on.select).toEqual(["c", "a"]);
    expect(on.tab).toEqual([0, 2]);
    expect(on.keys).toBe(1);
    fireEvent.keyDown(screen.getByRole("textbox", { name: "field" }), { key: "j" });
    expect(on.select).toHaveLength(2);
  });

  it("the sheet lists the keys and closes on Esc", () => {
    const close = vi.fn();
    render(<KeysSheet onClose={close} />);
    expect(screen.getByRole("dialog", { name: "Keyboard" })).toHaveTextContent("Next job");
    fireEvent.keyDown(window, { key: "Escape" });
    expect(close).toHaveBeenCalled();
  });
});

describe("Expand", () => {
  it("keeps a closed body out of reach until opened", () => {
    render(<Expand label="The maths"><button type="button">inside</button></Expand>);
    expect(screen.queryByRole("button", { name: "inside" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /The maths/ }));
    expect(screen.getByRole("button", { name: "inside" })).toBeInTheDocument();
  });
});
