// Owner 10:50 (lane draft): the tailor flags a paragraph that repeats the ad (event "flag"). The writer says so on one
// line under that paragraph, with a one-click redraft (mode "alts" for that paragraph, the first alternative taken).
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { CoverEvent, Dials } from "../lib/cover";

const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const P1 = "I am applying for the Platform role.";
const P2 = "You need Go, Kubernetes and on-call experience.";

// jsdom has no hit testing: the click's pointer moves reach the writer's pointer layer.
beforeAll(() => { (document as unknown as Record<string, unknown>).elementFromPoint ??= () => null; });

describe("owner 10:50: a paragraph that restates the ad", () => {
  it("says so under it and redrafts it in one click", async () => {
    const write = async function* (): AsyncGenerator<CoverEvent> {
      for (const t of [`${P1}\n\n`, P2]) yield { type: "token", text: t };
      yield { type: "flag", para: 1, kind: "restates_ad", message: "This paragraph repeats the ad, rewrite it?" };
      yield { type: "done" };
    };
    const alts = vi.fn(async () => ({ alts: ["I ran Go services on Kubernetes and took on-call for two years."] }));
    const { container } = render(<SpaceshipWriter write={write} base={BASE} alts={alts} />);
    const note = await waitFor(() => { const n = container.querySelector<HTMLElement>(".sp-paraflag"); expect(n).not.toBeNull(); return n!; }, { timeout: 8000 });
    expect(note).toHaveTextContent("This paragraph repeats the ad, rewrite it?");
    await userEvent.setup().click(screen.getByRole("button", { name: "Redraft" }));
    const [, before, para, after] = alts.mock.calls[0] as unknown as [Dials, string, string, string];
    expect(before).toBe(`${P1}\n\n`);
    expect(para).toBe(P2);
    expect(after).toBe("");
    await waitFor(() => expect(container.querySelector(".sp-paraflag")).toBeNull());
    expect(container.querySelector(".sp-text")?.textContent?.replace(/\s+/g, " ")).toMatch(/I ran Go services on Kubernetes/);
  }, 15000);
});
