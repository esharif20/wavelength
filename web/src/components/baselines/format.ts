/** "9 h 38 m", "42 m", "3 d 4 h"; seconds under a minute read "under 1 m". */
export function duration(s: number): string {
  const m = Math.floor(Math.abs(s) / 60);
  if (m < 1) return "under 1 m";
  if (m < 60) return `${m} m`;
  const h = Math.floor(m / 60);
  if (h < 24) return m % 60 ? `${h} h ${m % 60} m` : `${h} h`;
  const d = Math.floor(h / 24);
  return h % 24 ? `${d} d ${h % 24} h` : `${d} d`;
}

const clock = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hour12: false, timeZone: "UTC" });
/** "2 Dec, 14:05 UTC". */
export const stamp = (iso: string) => `${clock.format(new Date(iso)).replace(" at ", ", ")} UTC`;

export const SOURCE_NAME = { linkedin_alert: "LinkedIn", capture: "Trackr capture" } as const;

/** Share of baseline jobs we already had, as a whole percent; null when nothing was seen. */
export const coverage = (hadFirst: number, seen: number) => (seen ? Math.round((hadFirst / seen) * 100) : null);
