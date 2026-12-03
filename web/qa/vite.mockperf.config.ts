// Production build of the mock site (mock.html) for lag traces: dev-mode React is several times slower and
// would hide what a real build does. `npx vite build --config qa/vite.mockperf.config.ts` then
// `npx vite preview --config qa/vite.mockperf.config.ts`; NOMIN=1 keeps names readable in a CPU profile.
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
export default defineConfig({
  root: new URL("..", import.meta.url).pathname,
  plugins: [react(), tailwindcss()],
  build: { outDir: "qa/out/mockperf", emptyOutDir: true, target: "esnext", minify: process.env.NOMIN ? false : "oxc", rollupOptions: { input: "mock.html" } },
  preview: { port: 5203, strictPort: true },
});
