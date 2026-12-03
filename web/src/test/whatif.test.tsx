import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { WhatIfPanel } from "../components/whatif/WhatIfPanel";
import { TastePanel } from "../components/taste/TastePanel";
import { describeChange, mockTaste, parseSkills, previewLine } from "../lib/whatif";

describe("whatif helpers", () => {
  it("parses, trims and de-duplicates skills", () => {
    expect(parseSkills(" Go, go ,Rust;\nKubernetes", ["rust"])).toEqual(["Go", "Kubernetes"]);
  });
  it("writes changes with a real minus", () => {
    expect(describeChange(0.45, 0.3)).toBe("0.45 → 0.30 (−0.15)");
  });
  it("previews adds and drops", async () => {
    const t = await mockTaste();
    expect(previewLine(t.proposals[0])).toBe("Adds 1 job, drops 1.");
    expect(previewLine({ ...t.proposals[0], add: [], drop: [] })).toBe("No current job changes.");
  });
});

describe("WhatIfPanel", () => {
  it("sends added skills and shows +N roles", async () => {
    const load = vi.fn().mockResolvedValue({ skills: [{ skill: "Rust", crosses: 4, split: { level: 3, stretch: 1 } }] });
    render(<WhatIfPanel load={load} />);
    await userEvent.type(screen.getByLabelText("Skills to add"), "Rust");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(load).toHaveBeenCalledWith(["Rust"]));
    expect(await screen.findByRole("cell", { name: /4/ })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Remove Rust" }));
    expect(screen.queryByRole("table")).toBeNull();
  });
  it("shows a failed request", async () => {
    render(<WhatIfPanel load={() => Promise.reject(new Error("budget used"))} />);
    await userEvent.type(screen.getByLabelText("Skills to add"), "Go{enter}");
    expect(await screen.findByRole("alert")).toHaveTextContent("budget used");
  });
});

describe("TastePanel", () => {
  it("accepts a proposal once", async () => {
    const accept = vi.fn().mockResolvedValue(undefined);
    const load = () => mockTaste();
    render(<TastePanel load={load} accept={accept} />);
    await userEvent.click(await screen.findByRole("button", { name: "Accept change to Systems" }));
    await waitFor(() => expect(accept).toHaveBeenCalledOnce());
    expect(await screen.findByRole("button", { name: "Accept change to Systems" })).toBeDisabled();
    expect(screen.getByText("Backend Engineer, Acme")).toBeInTheDocument();
  });
});
