import { describe, expect, it } from "vitest";
import type { InboxItem } from "../../lib/jobtypes";
import { sameRow } from "./InboxView";

const event = { title: "Fictional Engineer", url: "https://example.com/1", source: "ashby", published_at: "2026-12-01T10:00:00Z" };
const item = (score: number, extra: Partial<InboxItem> = {}) =>
  ({ event_id: "e1", kind: "job", score, threshold: 0.6, contributions: { cv: score }, event, ...extra }) as unknown as InboxItem;
const props = (it: InboxItem, more = {}) => ({ it, on: false, onSelect: () => {}, ...more });

describe("sameRow", () => {
  const onSelect = () => {};
  it("skips a re-render when a rescore leaves the shown score (2 dp) and everything else as it was", () => {
    expect(sameRow(props(item(0.701), { onSelect }), props(item(0.704), { onSelect }))).toBe(true);
  });
  it("re-renders when the shown score moves", () => {
    expect(sameRow(props(item(0.70), { onSelect }), props(item(0.71), { onSelect }))).toBe(false);
  });
  it("re-renders when anything else the row draws changes", () => {
    expect(sameRow(props(item(0.7), { onSelect }), props(item(0.7, { threshold: 0.65 }), { onSelect }))).toBe(false);
    expect(sameRow(props(item(0.7), { onSelect }), props(item(0.7), { onSelect, on: true }))).toBe(false);
    expect(sameRow(props(item(0.7), { onSelect }), props(item(0.7, { application: { state: "shortlist" } } as never), { onSelect }))).toBe(false);
  });
});
