import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { Dial } from "./Dial";
import { graduationsOf, numeralOf } from "../../lib/hud";

function Harness(p: { steps?: number; onCommit?(v: number): void }) {
  const [v, setV] = useState(0.5);
  return <Dial id="t" label="Stretch" value={v} onChange={setV} onCommit={p.onCommit} left="Me" right="Job" valueText={`${Math.round(v * 100)} percent`} steps={p.steps} />;
}

describe("Dial HUD (Spaceship S3)", () => {
  it("draws 40 graduations on a continuous dial, numbered every 10, and none on a stepped one", () => {
    const g = graduationsOf(0, 1);
    expect(g).toHaveLength(41);
    expect(g.filter((x) => x.label !== undefined).map((x) => x.label)).toEqual(["0", ".25", ".50", ".75", "1.0"]);
    expect(numeralOf(0.625)).toBe(".63");
    const { container, unmount } = render(<Harness />);
    expect(container.querySelectorAll(".dial-grad line")).toHaveLength(41);
    expect(container.querySelectorAll(".dial-grad line.is-major")).toHaveLength(5);
    unmount();
    const stepped = render(<Harness steps={5} />);
    expect(stepped.container.querySelector(".dial-grad")).toBeNull();
    expect(stepped.container.querySelectorAll(".dial-tick")).toHaveLength(5);
  });

  it("keeps the slider role and keys, and shows a live readout that is orange only while dragging", () => {
    const commits: number[] = [];
    const { container } = render(<Harness onCommit={(v) => commits.push(v)} />);
    const slider = screen.getByRole("slider", { name: "Stretch" });
    fireEvent.keyDown(slider, { key: "ArrowRight" });
    expect(slider).toHaveAttribute("aria-valuenow", "0.55");
    expect(commits).toEqual([0.55]);
    const readout = container.querySelector(".dial-readout")!;
    expect(readout).toHaveTextContent(".55");
    expect(readout).not.toHaveAttribute("data-live");
    const track = container.querySelector(".dial-track")!;
    fireEvent.pointerDown(track, { clientX: 0, pointerId: 1 });
    expect(readout).toHaveAttribute("data-live");
    fireEvent.pointerUp(window, { pointerId: 1 });
    expect(readout).not.toHaveAttribute("data-live");
  });

  it("moves the thumb and fill by one custom property, never by left or width", () => {
    const { container } = render(<Harness />);
    const track = container.querySelector<HTMLElement>(".dial-track")!;
    expect(track.style.getPropertyValue("--p")).toBe("0.5");
    expect(container.querySelector<HTMLElement>(".dial-thumb")!.style.left).toBe("");
    expect(container.querySelector<HTMLElement>(".dial-fill")!.style.width).toBe("");
  });
});
