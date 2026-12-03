import { describe, expect, it } from "vitest";
import { age, postedKnown } from "../lib/jobs";
import { sortHits } from "../components/jobs/SearchView";
import type { SearchHit } from "../lib/jobtypes";

const now = Date.parse("2026-12-03T12:00:00Z");

describe("posted dates (JR-44)", () => {
  it("reads a missing, zero or future date as unknown, never as thousands of days ago", () => {
    expect(postedKnown("0001-01-01T00:00:00Z", now)).toBe(false);
    expect(postedKnown("", now)).toBe(false);
    expect(postedKnown("1999-12-31", now)).toBe(false);
    expect(postedKnown("2027-01-01", now)).toBe(false);
    expect(postedKnown("2026-11-30T00:00:00Z", now)).toBe(true);
    expect(age("0001-01-01T00:00:00Z", now)).toBe("date unknown");
    expect(age("2026-11-30T12:00:00Z", now)).toBe("3 days ago");
  });

  it("sorts newest first with undated postings last", () => {
    const h = (id: string, published_at: string, score: number) => ({ event_id: id, published_at, score }) as SearchHit;
    const hits = [h("old", "2026-11-01", 0.9), h("none", "", 0.95), h("new", "2026-12-02", 0.7)];
    expect(sortHits(hits, "newest").map((x) => x.event_id)).toEqual(["new", "old", "none"]);
    expect(sortHits(hits, "score")).toBe(hits);
  });
});

import { roleType } from "../lib/roletype";

describe("role types (JR-51)", () => {
  it("agrees with jobclass.RoleType on the main cases", () => {
    expect(roleType("Industrial Placement, Software")).toBe("placement");
    expect(roleType("Software Engineering Intern")).toBe("internship");
    expect(roleType("Graduate Software Engineer")).toBe("graduate");
    expect(roleType("Junior Rust Developer")).toBe("junior");
    expect(roleType("Software Engineer")).toBe("unstated");
    expect(roleType("Software Engineer", "grad")).toBe("graduate");
    expect(roleType("Senior Graduate Recruiter")).toBe("experienced");
  });
});
