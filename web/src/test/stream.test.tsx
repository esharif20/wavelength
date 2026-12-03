import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { changedWords, DiffText, SoundToggle, StatusStrip, StreamText } from "../components/stream";
import { heard, isSoundOn, setSoundOn } from "../lib/sound/engine";
import { sounds } from "../lib/sound/sounds";

const reduceMotion = (on: boolean) => {
  Object.defineProperty(window, "matchMedia", { configurable: true, writable: true, value: ((q: string) => ({ matches: on && q.includes("reduce"), media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, onchange: null, dispatchEvent: () => false })) as typeof window.matchMedia });
};

describe("Stream feel (JR-23)", () => {
  beforeEach(() => { heard.length = 0; localStorage.clear(); setSoundOn(true); reduceMotion(false); });

  it("lands only the words that stream in after mount, and ticks once per batch", () => {
    const { container, rerender } = render(<StreamText text="Cached words stay put" />);
    expect(container.querySelectorAll(".land")).toHaveLength(0);
    rerender(<StreamText text="Cached words stay put and two" />);
    expect([...container.querySelectorAll(".land")].map((e) => e.textContent)).toEqual(["and", "two"]);
    expect(heard).toEqual(["words"]);
  });

  it("is silent with sound off, and remembers the switch", async () => {
    render(<SoundToggle />);
    const btn = screen.getByRole("button", { name: "Sound" });
    expect(btn).toHaveAttribute("aria-pressed", "true");
    await userEvent.setup().click(btn);
    expect(btn).toHaveAttribute("aria-pressed", "false");
    expect(localStorage.getItem("wl-sound")).toBe("off");
    expect(isSoundOn()).toBe(false);
    const { rerender } = render(<StreamText text="one" />);
    rerender(<StreamText text="one two three" />);
    sounds.ladderReady(0); sounds.rejected(0); sounds.jobArrived(0.8, 0); sounds.step(2, 4, 0);
    expect(heard).toEqual([]);
  });

  it("does not animate under reduced motion, but the words still arrive", () => {
    reduceMotion(true);
    const { container, rerender } = render(<StreamText text="a" />);
    rerender(<StreamText text="a b c" />);
    expect(container.textContent).toBe("a b c");
    expect(container.querySelectorAll(".land")).toHaveLength(0);
  });

  it("animates only the words that changed between two versions", () => {
    expect(changedWords("Built a Go service", "Built a Go platform service")).toEqual([false, false, false, true, false]);
    const { container } = render(<DiffText prev="Moved three services" text="Moved three internal services" />);
    expect([...container.querySelectorAll(".land")].map((e) => e.textContent)).toEqual(["internal"]);
  });

  it("under reduced motion still marks the changed words on a swap, with no animation (spaceship gap #3)", () => {
    reduceMotion(true);
    const { container } = render(<DiffText prev="Moved three services" text="Moved three internal services" />);
    expect(container.querySelectorAll(".land")).toHaveLength(0);
    expect([...container.querySelectorAll(".landed")].map((e) => e.textContent)).toEqual(["internal"]);
  });

  it("shows real readings with a dash for what is not measured yet, and flashes a changed one", () => {
    const r = (tokens: number) => [{ name: "tokens", label: "tokens", title: "Tokens written", value: tokens }, { name: "rate", label: "rate", title: "Tokens per second", suffix: "tok/s" }];
    const { container, rerender } = render(<StatusStrip label="Readings" readings={r(3)} />);
    expect(screen.getByLabelText("Readings")).toHaveTextContent("rate–");
    expect(container.querySelectorAll(".land")).toHaveLength(0);
    act(() => rerender(<StatusStrip label="Readings" readings={r(4)} />));
    expect(container.querySelector('[data-field="tokens"] .land')).toHaveTextContent("4");
  });
});
