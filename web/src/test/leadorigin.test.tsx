// Cover feel 2 (Lead review): a selection outside the letter leads it by where it came from. Words marked as the ad's
// are "from the ad" (source ad); the CV evidence lines are "from your CV" (source cv); anything else, such as our own
// "+ reason" lines, is not taken.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nI ran Go services at scale.\n\nBest wishes.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
// eslint-disable-next-line require-yield
const write = async function* () { throw new Error("no write in this test"); };

function selectIn(el: HTMLElement) {
  const r = document.createRange();
  r.selectNodeContents(el);
  getSelection()!.removeAllRanges();
  getSelection()!.addRange(r);
  fireEvent.mouseUp(el);
}

describe("lead origin", () => {
  it("ad words are from the ad, CV lines from your CV, our reasons nothing", async () => {
    render(<>
      <SpaceshipWriter write={write} base={BASE} initial={LETTER} />
      <p data-lead-source="ad">on-call rota for payments</p>
      <ol data-lead-source="cv"><li>Ran Kubernetes clusters in production</li></ol>
      <ul className="select-none"><li>Your CV fits the requirements strongly</li></ul>
    </>);
    await waitFor(() => expect(screen.getByTestId("cover-text").textContent).toMatch(/Platform role/));
    await act(async () => { selectIn(screen.getByText("on-call rota for payments")); });
    await act(async () => { selectIn(screen.getByText("Ran Kubernetes clusters in production")); });
    await act(async () => { selectIn(screen.getByText("Your CV fits the requirements strongly")); });
    const chips = await screen.findByRole("list", { name: "Emphasis from the ad or your CV" });
    const items = within(chips).getAllByRole("listitem").map((li) => [li.dataset.source, li.textContent?.replace("×", "").trim()]);
    expect(items).toEqual([
      ["ad", "on-call rota for payments from the ad"],
      ["cv", "Ran Kubernetes clusters in production from your CV"],
    ]);
  });
});
