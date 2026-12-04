// Cover v5 gap questions: one question per gap card, a short answer with an optional CV section, saved once; the
// answers are listed and deleted in Profile; evidence from an answer says so.
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { GapQuestion } from "../components/cover/GapQuestion";
import { ApiRequestError } from "../lib/api";
import { askOf, fromOf, sectionsOf } from "../lib/gapanswers";

describe("gap questions", () => {
  it("asks with the requirement cut to six words", () => {
    expect(askOf("Experience running Kubernetes clusters in production at scale.")).toBe("Have you done experience running Kubernetes clusters in production…? Where?");
    expect(askOf("On-call")).toBe("Have you done on-call? Where?");
    expect(sectionsOf({ bullets: [{ id: "1", section: "Acme", text: "x" }, { id: "2", section: "Acme", text: "y" }, { id: "3", section: "Thesis", text: "z" }] }))
      .toEqual(["Acme", "Thesis"]);
    expect(fromOf("answer:abc")).toBe("from your answer");
    expect(fromOf("b1")).toBe("from your CV");
  });

  it("saves one answer of at most 280 characters with the section picked", async () => {
    const put = vi.fn(async (b: { text: string; requirement: string; section?: string }) => ({ id: "a".repeat(16), created_at: "", ...b }));
    const u = userEvent.setup();
    render(<GapQuestion requirement="Japanese" api={{ putGapAnswer: put }} sections={["Acme", "Thesis"]} />);
    await u.click(screen.getByRole("button", { name: "Answer: Have you done japanese? Where?" }));
    const form = screen.getByRole("form", { name: "Have you done japanese? Where?" });
    const box = within(form).getByRole("textbox");
    expect(box).toHaveAttribute("maxLength", "280");
    expect(within(form).getByRole("button", { name: "Save answer" })).toBeDisabled();
    await u.type(box, "JLPT N2, used daily at Acme");
    await u.selectOptions(within(form).getByRole("combobox"), "Acme");
    await u.click(within(form).getByRole("button", { name: "Save answer" }));
    await waitFor(() => expect(put).toHaveBeenCalledWith({ text: "JLPT N2, used daily at Acme", requirement: "Japanese", section: "Acme" }));
    expect(await screen.findByRole("status")).toHaveTextContent(/from your answer/);
  });

  it("says why a save was refused", async () => {
    const put = vi.fn(async () => { throw new ApiRequestError(400, "invalid", "the section is not one of your CV's"); });
    const u = userEvent.setup();
    render(<GapQuestion requirement="Japanese" api={{ putGapAnswer: put }} sections={[]} />);
    await u.click(screen.getByRole("button", { name: /^Answer:/ }));
    await u.type(screen.getByRole("textbox"), "x");
    await u.click(screen.getByRole("button", { name: "Save answer" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("the section is not one of your CV's");
  });

  it("asks nothing outside the Job Radar", () => {
    const { container } = render(<GapQuestion requirement="Japanese" />);
    expect(container).toBeEmptyDOMElement();
  });
});
