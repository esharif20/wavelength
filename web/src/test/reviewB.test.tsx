// Review cover-v3-B (.tsf/review/cover-v3-B.md), the web half: each defect as a test.
import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { ApiRequestError } from "../lib/api";
import type { CoverEvent, Dials } from "../lib/cover";

const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

describe("Cover v3 B review", () => {
  it("#1: the writer's own retry of a first draft that wrote nothing is not a Regenerate (not fresh)", async () => {
    const asks: { prefix: string; fresh?: boolean }[] = [];
    const write = async function* (_d: Dials, prefix: string, _s: AbortSignal, fresh?: boolean): AsyncGenerator<CoverEvent> {
      asks.push({ prefix, fresh });
      if (asks.length === 1) throw new ApiRequestError(502, "invalid", "model unavailable");
      yield { type: "token", text: "I build payment systems in Go." };
      yield { type: "done", text: "I build payment systems in Go." };
    };
    render(<SpaceshipWriter write={write} base={BASE} />);
    await waitFor(() => expect(asks).toHaveLength(2), { timeout: 4000 });
    expect(asks.map((a) => [a.prefix, !!a.fresh])).toEqual([["", false], ["", false]]);
  });

  it("#5: a pass that ends with no words is a failure: asked twice, then the writer stops and says so", async () => {
    let asks = 0;
    // eslint-disable-next-line require-yield
    const write = async function* (): AsyncGenerator<CoverEvent> { asks++; yield { type: "done", text: "" }; };
    render(<SpaceshipWriter write={write} base={BASE} />);
    await waitFor(() => expect(asks).toBe(2), { timeout: 4000 });
    await waitFor(() => expect(screen.getByRole("alert", { name: "The writer stopped" })).toBeInTheDocument(), { timeout: 4000 });
    await wait(2500);
    expect(asks).toBe(2);
  }, 12000);
});
