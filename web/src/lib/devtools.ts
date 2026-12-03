/** Dev-only simulators (arrival pop-up, upload loader): in `vite dev`, or in sample mode with ?devtools in the URL. */
export const devTools = (sample: boolean) =>
  import.meta.env.DEV || (sample && typeof location !== "undefined" && new URLSearchParams(location.search).has("devtools"));
