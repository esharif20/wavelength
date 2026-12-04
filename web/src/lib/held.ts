/**
 * Whether a dial is held right now. Canvas loops elsewhere on the page (the Live dock) skip their draws while it is,
 * and CSS pauses decorative animation under html[data-held], so the frames of a drag go to the list and the radar.
 * Not React state: setting it must not re-render anything.
 */
export const held = {
  now: false,
  set(on: boolean) {
    held.now = on;
    if (typeof document !== "undefined") document.documentElement.toggleAttribute("data-held", on);
  },
};
