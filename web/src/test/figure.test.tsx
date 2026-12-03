import { act, render } from "@testing-library/react";
import { Figure } from "../components/bits";

describe("Figure", () => {
  it("writes a whole number out at once, with no rolling digit strip that could read as a dash", () => {
    const { container, rerender } = render(<p><Figure value={0} decimals={0} /> picked</p>);
    for (const v of [1, 9, 0, 12]) {
      rerender(<p><Figure value={v} decimals={0} /> picked</p>);
      expect(container.textContent).toBe(`${v} picked`);
      expect(container.querySelector("[aria-hidden]")).toBeNull();
    }
    act(() => {});
  });

  it("still rolls a decimal figure, and says the new value in text once settled", async () => {
    vi.useFakeTimers();
    const { container, rerender } = render(<Figure value={0.5} />);
    rerender(<Figure value={0.7} />);
    await act(async () => { await vi.advanceTimersByTimeAsync(900); });
    expect(container.textContent).toBe("0.70");
    vi.useRealTimers();
  });
});
