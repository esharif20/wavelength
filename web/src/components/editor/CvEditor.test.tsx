import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { EditorView } from "@codemirror/view";
import { describe, expect, it, vi } from "vitest";
import CvEditor from "./CvEditor";
import { CompileFailure, type CvEditorApi, type CvVersion } from "./client";
import type { PageRenderer } from "./PdfView";

// jsdom has no layout; CodeMirror measures ranges for the selection layer.
const noRects = () => Object.assign([], { item: () => null }) as unknown as DOMRectList;
Range.prototype.getClientRects ??= noRects;
Range.prototype.getBoundingClientRect ??= () => new DOMRect();

// Fictional source only (services/tailor/tests/fixtures/jake.tex is the real fixture; this is a stand-in).
const SRC = "\\documentclass{article}\n\\begin{document}\nJake Ryan\n\\end{document}\n";
const enc = (s: string) => new TextEncoder().encode(s).buffer as ArrayBuffer;
const dec = (b: ArrayBuffer) => new TextDecoder().decode(b);

const v1: CvVersion = { id: "v1", name: "Before the rewrite", created_at: "2026-12-01T10:00:00Z", sha256: "a", bytes: 10 };
const v2: CvVersion = { id: "v2", name: "", created_at: "2026-12-02T10:00:00Z", sha256: "b", bytes: 12 };

function fakeApi(over: Partial<CvEditorApi> = {}) {
  const api: CvEditorApi = {
    source: vi.fn(async () => SRC),
    preview: vi.fn(async (tex: string) => ({ pdf: enc("PDF:" + tex), latexMs: 400, ms: 520 })),
    warm: vi.fn(async () => undefined),
    versions: vi.fn(async () => ({ active: "v2", versions: [v2, v1] })),
    version: vi.fn(async (id: string) => ({ ...(id === "v1" ? v1 : v2), tex: id === "v1" ? "OLD SOURCE" : SRC })),
    save: vi.fn(async () => ({ version: { ...v2, id: "v3" }, created: true, profile: { bullets: [] } as never })),
    tailoredPdf: vi.fn(async () => enc("PDF")),
    cachedPdf: vi.fn(async () => null),
    freshPdf: vi.fn(async () => enc("PDF")),
    restore: vi.fn(async (id: string) => ({ active: id, profile: { bullets: [] } as never })),
    ...over,
  };
  return api;
}

// Draws one "page" whose text is the PDF bytes, so tests can read what is on the paper.
const renderer: PageRenderer = async (pdf, into) => {
  const c = document.createElement("canvas");
  c.dataset.src = dec(pdf);
  into.append(c);
  return 1;
};

const paper = () => document.querySelector<HTMLElement>(".cv-layer[data-front] canvas")?.dataset.src;
const view = () => EditorView.findFromDOM(screen.getByTestId("tex-editor").querySelector(".cm-editor") as HTMLElement)!;
const type = (text: string) => act(() => { const v = view(); v.dispatch({ changes: { from: v.state.doc.length, insert: text } }); });

describe("CvEditor", () => {
  it("warms the compiler, loads the source and shows it compiled", async () => {
    const api = fakeApi();
    render(<CvEditor api={api} renderer={renderer} delay={10} />);
    await waitFor(() => expect(paper()).toBe("PDF:" + SRC));
    expect(api.warm).toHaveBeenCalled();
    expect(view().state.doc.toString()).toBe(SRC);
    expect(screen.getByTestId("cv-status").textContent).toMatch(/Up to date · 1 page · 520 ms/);
  });

  it("typing recompiles after the pause and swaps the paper", async () => {
    const api = fakeApi();
    render(<CvEditor api={api} renderer={renderer} delay={10} />);
    await waitFor(() => expect(paper()).toBe("PDF:" + SRC));
    type("% edit");
    await waitFor(() => expect(paper()).toBe("PDF:" + SRC + "% edit"));
    expect(api.preview).toHaveBeenCalledTimes(2);
    // Only one layer is ever visible, and the swap leaves no blank front.
    expect(document.querySelectorAll(".cv-layer[data-front]")).toHaveLength(1);
  });

  it("an error keeps the last good paper and marks the line", async () => {
    let fail = false;
    const api = fakeApi({
      preview: vi.fn(async (tex: string) => {
        if (fail) throw new CompileFailure(400, "invalid", "did not compile", 3, ["! Missing $ inserted."]);
        return { pdf: enc("PDF:" + tex), latexMs: 1, ms: 2 };
      }),
    });
    render(<CvEditor api={api} renderer={renderer} delay={10} />);
    await waitFor(() => expect(paper()).toBe("PDF:" + SRC));
    fail = true;
    type("$x");
    await waitFor(() => expect(screen.getByTestId("cv-status").textContent).toBe("Line 3: Missing $ inserted. Showing the last good version."));
    expect(paper()).toBe("PDF:" + SRC);
    expect(document.querySelector(".cm-line.cm-tex-error")?.textContent).toBe("Jake Ryan");
  });

  it("save sends the draft and name, then reports the re-read profile", async () => {
    const api = fakeApi();
    const onProfile = vi.fn();
    render(<CvEditor api={api} renderer={renderer} delay={10} onProfile={onProfile} />);
    await waitFor(() => expect(paper()).toBeTruthy());
    const btn = screen.getByRole("button", { name: "Save version" });
    expect(btn).toBeDisabled();
    type("% more");
    expect(btn).toBeEnabled();
    fireEvent.change(screen.getByLabelText("Version name (optional)"), { target: { value: "Shorter" } });
    fireEvent.click(btn);
    await waitFor(() => expect(onProfile).toHaveBeenCalled());
    expect(api.save).toHaveBeenCalledWith(SRC + "% more", "Shorter");
    expect(screen.getByText(/Jobs are now scored against this version/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save version" })).toBeDisabled();
  });

  it("view is read only and returns to the draft; restore makes a version the source", async () => {
    const api = fakeApi();
    render(<CvEditor api={api} renderer={renderer} delay={10} />);
    await waitFor(() => expect(paper()).toBeTruthy());
    type("% draft");
    fireEvent.click(screen.getByRole("button", { name: /Versions/ }));
    const row = screen.getByText("Before the rewrite").closest("li")!;
    fireEvent.click(within(row).getByRole("button", { name: "View" }));
    await waitFor(() => expect(view().state.doc.toString()).toBe("OLD SOURCE"));
    await waitFor(() => expect(view().state.readOnly).toBe(true));
    await waitFor(() => expect(paper()).toBe("PDF:OLD SOURCE"));
    fireEvent.click(screen.getByRole("button", { name: "Back to my draft" }));
    expect(view().state.doc.toString()).toBe(SRC + "% draft");
    await waitFor(() => expect(view().state.readOnly).toBe(false));

    fireEvent.click(within(row).getByRole("button", { name: "Restore" }));
    await waitFor(() => expect(api.restore).toHaveBeenCalledWith("v1"));
    await waitFor(() => expect(view().state.doc.toString()).toBe("OLD SOURCE"));
    expect(screen.getByText(/Restored Before the rewrite/)).toBeInTheDocument();
  });

  it("a compiler that does not answer says so and keeps the paper", async () => {
    let down = false;
    const api = fakeApi({ preview: vi.fn(async (tex: string) => { if (down) throw new Error("502"); return { pdf: enc("PDF:" + tex), latexMs: 1, ms: 2 }; }) });
    render(<CvEditor api={api} renderer={renderer} delay={10} />);
    await waitFor(() => expect(paper()).toBeTruthy());
    down = true;
    type("x");
    await waitFor(() => expect(screen.getByTestId("cv-status").textContent).toBe("The compiler did not answer. Showing the last good version."));
  });
});
