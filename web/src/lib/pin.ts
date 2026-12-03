/** Which job is open while a dial is dragged. */
export type Pin = { id: string | null; sel?: string };

/**
 * While steering, the open job stays the one open when the drag began: the drag reorders the list, and "the top pick"
 * swapping mid-drag remounted Why and the dock on another job (lag trace 2026-12-03: the one long frame of a Steer
 * drag at 6x). A job the owner opens (the selection changes) always wins, because a released Stretch keeps steering
 * until the api's list lands. `natural` is the job that would be open with no drag.
 */
export function pinOpen(prev: Pin, steering: boolean, selected: string | undefined, natural: string | null): Pin {
  return !steering || prev.sel !== selected ? { id: natural, sel: selected } : prev;
}
