// Cover v6: the Letter view is the surface (no cards, checks or sentence tools); Plan holds them; a right-click on a
// sentence opens Lock, Swap evidence, Versions and Emphasise at the pointer.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { CoverAxes, Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale.\n\nBest wishes.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const READ: CoverAxes = { axes: [{ id: 0, label: "Go services", source: "requirement", value: 0.1, headroom: 0.9, para: 1, para_value: 0.3, sentences: [1],
  evidence: [{ bullet_id: "b1", text: "Built a Go job scheduler." }] }], gaps: [], dead_band: 0.05 } as unknown as CoverAxes;

beforeEach(() => localStorage.removeItem("wl.cover.view"));

function setup() {
  // eslint-disable-next-line require-yield
  const write = async function* () { throw new Error("no write in this test"); };
  const alts = vi.fn(async () => ({ alts: ["In my last role I scaled Go services."] }));
  render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} axes={async () => READ} lean={async () => ({})} alts={alts} keep={async () => {}} />);
  return { alts };
}

describe("cover v6 Letter and Plan", () => {
  it("opens on the Letter view with no cards; Plan shows them and is remembered", async () => {
    const u = userEvent.setup();
    setup();
    await waitFor(() => expect(screen.getByTestId("cover-text").textContent).toMatch(/Go services/));
    expect(screen.getByRole("tab", { name: "Letter" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("region", { name: "Steer this letter" })).toBeNull();
    expect(screen.getByRole("note")).toHaveTextContent("Select words or an ad phrase to emphasise it (Rewrite sits beside a selection) · hold the circle for directions · Esc undoes");
    await u.click(screen.getByRole("tab", { name: "Plan" }));
    expect(await screen.findByRole("region", { name: "Steer this letter" })).toBeInTheDocument();
    expect(localStorage.getItem("wl.cover.view")).toBe("plan");
  });

  it("a right-click on a sentence opens its menu; Versions asks for them; Esc closes", async () => {
    const u = userEvent.setup();
    const { alts } = setup();
    const el = screen.getByTestId("cover-text");
    await waitFor(() => expect(el.textContent).toMatch(/Go services/));
    const doc = document as Document & { caretRangeFromPoint?: (x: number, y: number) => Range | null };
    // The writer puts in a new text node when it repaints: read it at the click.
    doc.caretRangeFromPoint = () => { const node = el.firstChild!; const r = document.createRange(); r.setStart(node, node.textContent!.indexOf("Go services")); return r; };
    fireEvent.contextMenu(el, { clientX: 40, clientY: 60 });
    const menu = await screen.findByRole("menu", { name: "Sentence" });
    expect(within(menu).getAllByRole("menuitem").map((b) => b.textContent)).toEqual(["Lock", "Versions"]);
    await u.click(within(menu).getByRole("menuitem", { name: "Versions" }));
    await waitFor(() => expect(alts).toHaveBeenCalledTimes(1));
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.contextMenu(el, { clientX: 40, clientY: 60 });
    await screen.findByRole("menu", { name: "Sentence" });
    await u.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    Reflect.deleteProperty(doc, "caretRangeFromPoint");
    await act(async () => {});
  });
});
