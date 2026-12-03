import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { UploadProgress } from "../components/jobs/UploadProgress";

describe("UploadProgress (JR-57)", () => {
  it("marks finished stages, shows the counts, and ticks the inbox figures", () => {
    render(<UploadProgress stage="inbox" skills={12} bullets={30} fill={{ open: 900, passed_rules: 300, above_bar: 40, picked: 7 }} />);
    expect(screen.getByText("Reading your CV").previousSibling).toHaveTextContent("✓");
    expect(screen.getByText("12 skills, 30 bullets")).toBeInTheDocument();
    expect(screen.getByText(/900 open · 300 passed rules · 40 above bar · 7 picked/)).toBeInTheDocument();
    expect(screen.getByText("Filling your inbox").closest("li")).toHaveAttribute("aria-current", "step");
  });
  it("says what went wrong in plain words and retries", async () => {
    const retry = vi.fn();
    render(<UploadProgress stage="reading" error="Could not reach the server. Check your connection and retry." onRetry={retry} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Could not reach the server");
    await userEvent.setup().click(screen.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalled();
  });
});
