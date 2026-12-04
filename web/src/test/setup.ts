import "@testing-library/jest-dom/vitest";
import { afterAll, afterEach, beforeAll } from "vitest";
import { cleanup, configure } from "@testing-library/react";

// The full suite runs files in parallel on a laptop; 1 s (the default) flaked under load, 3 s has headroom.
configure({ asyncUtilTimeout: 3000 });
import { server } from "./server";
import { resetAxesReader } from "../lib/coveraxes";

// jsdom has neither; uPlot reads matchMedia at import time.
if (typeof matchMedia !== "function") {
  Object.defineProperty(window, "matchMedia", {
    value: (q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, onchange: null, dispatchEvent: () => false }),
  });
}
if (typeof ResizeObserver !== "function") {
  (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
}

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterEach(() => {
  cleanup();
  server.resetHandlers();
  localStorage.clear();
  sessionStorage.clear();
  resetAxesReader();
});
afterAll(() => server.close());
