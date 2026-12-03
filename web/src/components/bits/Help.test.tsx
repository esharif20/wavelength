import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Fold, Help } from "./Help";

describe("Help and Fold", () => {
  it("opens the help on click and closes it on Escape", async () => {
    const u = userEvent.setup();
    render(<p>Every job is scored.<Help label="your CV">Read in your browser.</Help></p>);
    expect(screen.queryByRole("note")).toBeNull();
    await u.click(screen.getByRole("button", { name: "About your CV" }));
    expect(screen.getByRole("note")).toHaveTextContent("Read in your browser.");
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("note")).toBeNull();
  });
  it("keeps a closed fold's body mounted, so a form inside keeps its state", async () => {
    const u = userEvent.setup();
    render(<Fold label="Replace your CV" summary="one file"><input aria-label="kept" /></Fold>);
    expect(screen.getByRole("button", { name: /^Replace your CV.*one file$/ })).toBeInTheDocument();
    const btn = screen.getByRole("button", { name: /^Replace your CV/ });
    await u.click(btn);
    await u.type(screen.getByLabelText("kept"), "abc");
    await u.click(btn);
    expect(screen.queryByRole("textbox")).toBeNull(); // hidden
    await u.click(btn);
    expect(screen.getByRole("textbox")).toHaveValue("abc");
  });
});
