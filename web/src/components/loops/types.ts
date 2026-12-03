/** JR-55 GET /loops: the three process-power numbers over the last `days`, each with its n. */
export interface Loops {
  days: number;
  min_n: number;
  first_to_know: { n: number; counted: number; had_first: number; missed: number; had_first_share: number; lead_median_h: number; backlog: number; enough: boolean };
  right_for_you: { shown: number; kept: number; kept_share: number; skips: number; wrong_level: number; wrong_level_share: number; enough: boolean };
  never_invents: { versions: number; refused: number; sentences: number; flagged: number; enough: boolean };
}
