import { CoverPreview } from "../cover/CoverPreview";
import { CoverCard } from "./CoverCard";
import { pinOpen, type Pin } from "../../lib/pin";
import { memo, useCallback, useDeferredValue, useEffect, useMemo, useRef, useState } from "react";
import { age, daysLeft, postedKnown, useLoad } from "../../lib/jobs";
import { isHiringSoon, partName, SIGNAL_LABEL, SKIP_LABEL, STATE_LABEL, type Activity, type ActivityEvent, type Inbox, type Market, type InboxItem, type Profile, type Rules, type SkipReason } from "../../lib/jobtypes";
import { href, navigate } from "../../lib/route";
import type { Weights } from "../../lib/types";
import { Figure, Segment, Working } from "../bits";
import { Help } from "../bits/Help";
import { Close, Plus } from "../shell/Icons";
import { IsoGrid, Panel, Tabs, tabPanelProps } from "../shell/Panel";
import { FitMap } from "./FitMap";
import { ProfileError, SampleLine, useJobs } from "./JobRadar";
import { TailorEditor } from "./TailorEditor";
import { CoverNote } from "./CoverNote";
import { Dial } from "./Dial";
import { dialToK, kToDial, perDay, PICK_DEFAULT, PICK_MANUAL, pickOf } from "./picky";
import { SpokeChips } from "./SpokeChips";
import { TripDock } from "./TripDock";
import { sounds } from "../../lib/sound/sounds";
import { useSteerSound } from "../../lib/sound/useSteerSound";
import { held } from "../../lib/held";
import { ShinyText } from "../fx/ShinyText";
import { KeysSheet, useJobKeys } from "./JobKeys";
import { WhyJob } from "./WhyJob";
import { useFlip } from "../../lib/flip";
import { useScrollCue } from "../../lib/scrollcue";
import { basisOf, dialLift, rerankPool } from "../../lib/live";
import { FillCounts, IdleStage } from "./IdleStage";
import { FromLinkedIn, fromLinkedIn } from "./FromLinkedIn";
import type { ExtraSkip } from "./WhyJob";
import { SHOW_ANYWAY } from "../../lib/liveradar";
import { HiddenBy } from "./HiddenBy";
import { BandBadge, CantApply, HideBlockedToggle, useHideBlocked, VerdictNotes } from "./Eligibility";
import { RoleChips } from "./RoleChips";
import { ROLE_LABEL, type RoleType } from "../../lib/roletype";
import { JobsTour } from "./JobsTour";
import { CompanyChip } from "./CompanyChip";
import { useCompanyResearch } from "../../lib/coverresearch";
import { CompanyMark, MATCH_TEXT, MatchBadge, matchLevel, RoleBadge, SourceMark } from "../bits/CompanyMark";

// Windows on each posting's own date, not the day it reached us (JR-44).
const WITHIN = { "3d": 72, "7d": 168, "14d": 336, "30d": 720 } as const;
type Within = keyof typeof WITHIN;
const WITHIN_LABEL: Record<Within, string> = { "3d": "3 days", "7d": "7 days", "14d": "14 days", "30d": "30 days" };
const TAILORABLE = new Set(["shortlist", "tailoring", "ready", "applied", "interview"]);

/** How picky: the rank dial, the calibrated bar it gives, and the way back from a manual bar. */
function PickyDial({ p, picky, setPicky, disabled, onSave }: { p: Profile; picky: number | null; setPicky(v: number | null): void; disabled: boolean; onSave(b: { pick_k: number }): Promise<unknown> }) {
  const manual = p.pick_k === PICK_MANUAL;
  const k = manual ? PICK_DEFAULT : pickOf(p.pick_k);
  const shown = picky !== null ? dialToK(picky) : k;
  return (
    <>
      <Dial id="how-picky" label="How picky" min={0} max={1} step={0.01} value={picky ?? kToDial(k)} disabled={disabled || manual}
        onChange={setPicky} onCommit={(v) => { void onSave({ pick_k: dialToK(v) }).finally(() => setPicky(null)); }}
        left="Broad" right="Picky" valueText={perDay(shown)} />
      {manual ? (
        <p className="t-meta m-0 flex flex-wrap items-center gap-2" data-testid="picky-bar">
          <span>Manual bar <span className="t-data text-ink-strong">{p.threshold.toFixed(2)}</span></span>
          <button type="button" className="btn ghost t-tab" onClick={() => void onSave({ pick_k: PICK_DEFAULT })}>Use automatic</button>
        </p>
      ) : (
        <p className="t-meta m-0" aria-live="polite" data-testid="picky-bar">
          {picky !== null && dialToK(picky) !== k ? "Let go to save." : <>bar <span className="t-data text-ink-strong">{p.threshold.toFixed(2)}</span>: your top {k} this month</>}
        </p>
      )}
    </>
  );
}

/** One plain line: how far over the bar, and what carried it. */
export function whyLine(it: InboxItem): string {
  const c = it.contributions;
  const over = it.score - it.threshold;
  const head = over >= 0 ? `Matched ${it.score.toFixed(2)} ≥ bar ${it.threshold.toFixed(2)}` : `${it.score.toFixed(2)}, ${Math.abs(over).toFixed(2)} under the bar`;
  const said: Record<string, string> = { cv: "your CV", base: "your CV", target: "target role" };
  const base = ["cv", "target", "base"].filter((k) => k in c).map((k) => `${said[k]} ${c[k].toFixed(2)}`);
  const dial = Object.entries(c).filter(([k]) => !["cv", "target", "base"].includes(k)).sort((a, b) => Math.abs(b[1]) - Math.abs(a[1]))[0];
  const tail = dial && Math.abs(dial[1]) >= 0.005 ? `; ${partName(dial[0])} ${dial[1] >= 0 ? "+" : "−"}${Math.abs(dial[1]).toFixed(2)}` : "";
  return `${head}: ${base.join(", ")}${tail}.`;
}

/** Requirements met: those whose best CV bullet scores at least 0.6. */
export const metCount = (it: InboxItem) => (it.requirement_fit ?? []).filter((f) => f.score >= 0.6).length;

/**
 * The Job workbench. List: today's picks and filters. Stage: the job against your CV, then the tailor editor
 * once kept. Details: the exact why, dials, Stretch, keep or skip. Dock: the job's trip and the event log.
 */
/** Starting weight of an own spoke the owner just added. */
export const NEW_SPOKE_WEIGHT = 0.25;

export function InboxView({ selected, tab: tabArg }: { selected?: string; tab?: "fit" | "tailor" }) {
  const { api, profile, sample, setProfile, reloadProfile } = useJobs();
  const [within, setWithin] = useState<Within>("30d");
  // The picks shown now: the api holds them unless beaten (radar v2), so a dial release does not re-draw the list.
  const keepRef = useRef<string[]>([]);
  const [inbox, reload, setInbox] = useLoad<Inbox>((a) => a.inbox(within, keepRef.current), api, within);
  const [activity, reloadActivity] = useLoad<Activity>((a) => a.activity(), api);
  const [market] = useLoad<Market>((a) => a.market("seen"), api);
  const [said, setSaid] = useState<{ text: string; undo?: () => void; more?: { ask: string; label: string; run(): void } } | null>(null);
  const [fold, setFold] = useState(false);
  // The filters fold into one summary row at every width, so the first jobs are on the first screen (impeccable #5;
  // this one fold replaces the phone-only one).
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [oldFold, setOldFold] = useState(false);
  const [underFold, setUnderFold] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);

  const cut = Date.now() - WITHIN[within] * 3600e3;
  // A posting with no usable date stays in the window: the api ranks it after dated ones.
  const inWindow = (it: InboxItem) => !postedKnown(it.event.published_at) || Date.parse(it.event.published_at) >= cut;
  const data = inbox.state === "ready" ? inbox.data : null;
  // The api's list is at the saved Stretch: the preview has done its job.
  useEffect(() => { setSaving(null); setLiveStretch(null); }, [data]);
  // Hiring-soon cards (JR-22) come through the same inbox but are not jobs: own rows, no score, not counted.
  const soon = useMemo(() => [...(data?.top ?? []), ...(data?.below.items ?? [])].filter(isHiringSoon), [data]);
  // JR-49: while a dial is dragged (`live`), the list re-ranks here from the api's dot products, no request; the
  // weights are saved when the drag is released.
  const [live, setLiveNow] = useState<Weights | null>(null);
  // A drag's moves land at most once per frame: at 6x a pointer sends several moves per frame, and each one re-rendered
  // the stage, Why and the list (lag trace 2026-12-03). Clearing (null, on save) cancels any move still waiting.
  const pendingLive = useRef<Weights | null>(null);
  const liveFrame = useRef(0);
  const setLive = useCallback((w: Weights | null) => {
    pendingLive.current = w;
    if (w === null) { cancelAnimationFrame(liveFrame.current); liveFrame.current = 0; setLiveNow(null); return; }
    if (!liveFrame.current) liveFrame.current = requestAnimationFrame(() => { liveFrame.current = 0; setLiveNow(pendingLive.current); });
  }, []);
  useEffect(() => () => cancelAnimationFrame(liveFrame.current), []);
  // A Stretch being dragged: the list re-ranks at it from the dots (exact, rescore.ts rebase) until the api's list lands.
  const [liveStretch, setLiveStretch] = useState<number | null>(null);
  // From a dial's release until the api's list lands (3 to 4 s on live, lag trace): the list says so and Stretch,
  // which the browser cannot preview, shows its pending ring.
  const [saving, setSaving] = useState<"weights" | "stretch" | null>(null);
  const basis = useMemo(() => basisOf(data?.spoke_ids, data?.dots, [...(data?.top ?? []), ...(data?.below.items ?? [])].filter((x) => !isHiringSoon(x)), data?.mix), [data]);
  // F5: the inbox always follows the weights in the browser (the drag's, else the saved ones). The api's inbox can lag a save; the
  // re-rank equals its scores once it has caught up (the 1e-6 rescore contract), so nothing is shown twice.
  const saved = profile.state === "ready" ? profile.data.weights : undefined;
  // The bar is the CV match's own and does not move with the dials (radar v2), so a drag judges against it.
  const bar = profile.state === "ready" ? profile.data.threshold : undefined;
  // Today's list and the rest re-rank as one pool, split where the api splits them, so its reply after a save lands
  // without reshuffling what the drag left (lag trace, .tsf/review/lag.md).
  const dated = (it: InboxItem) => postedKnown(it.event.published_at);
  const hb = useHideBlocked();
  // "Show anyway" on a job the rules removed: it joins today's list at once (the api learns from the label; its list may take a refill).
  const [forced, setForced] = useState<InboxItem[]>([]);
  useEffect(() => {
    const on = (e: Event) => {
      const ev = (e as CustomEvent<ActivityEvent>).detail;
      setForced((f) => (f.some((x) => x.event_id === ev.event_id) ? f : [{
        event_id: ev.event_id, kind: "job", score: ev.score, threshold: ev.bar, contributions: {}, shown_anyway: true,
        event: { title: ev.title, url: ev.url, source: "", published_at: "", company: ev.company },
      } as unknown as InboxItem, ...f]));
    };
    window.addEventListener(SHOW_ANYWAY, on);
    return () => window.removeEventListener(SHOW_ANYWAY, on);
  }, []);
  // The window and the dates are read once per inbox, not on every move of a drag (lag trace: postedKnown per item
  // per move); the re-rank looks them up by id because it returns new item objects.
  const pool = useMemo(() => {
    const t = data?.top.filter((x) => !isHiringSoon(x) && inWindow(x)) ?? [];
    const b = data?.below.items.filter((x) => !isHiringSoon(x) && inWindow(x)) ?? [];
    const u = data?.under_bar?.items.filter((x) => !isHiringSoon(x) && inWindow(x)) ?? [];
    const isDated = new Set([...t, ...b, ...u].filter(dated).map((x) => x.event_id));
    return { t, b, u, dated: (it: InboxItem) => isDated.has(it.event_id) };
  }, [data, within]); // eslint-disable-line react-hooks/exhaustive-deps
  // The dragged handle follows `live` at once; the list and Why follow a deferred copy, which React renders in
  // interruptible slices, so a re-rank never holds a frame (lag trace 2026-12-03: one 20-30 ms render per reorder at 6x).
  const liveList = useDeferredValue(live);
  const liveStretchList = useDeferredValue(liveStretch);
  const { top: top0, below: below0, under: under0 } = useMemo(() => {
    const w = liveList ?? saved;
    return w && basis ? rerankPool(pool.t, pool.b, basis, w, pool.dated, liveStretchList ?? undefined, { bar, under: pool.u })
      : { top: pool.t, below: pool.b, under: pool.u };
  }, [pool, liveList, saved, basis, liveStretchList, bar]);
  keepRef.current = top0.map((x) => x.event_id);
  const older0 = useMemo(() => [...(data?.older?.items ?? []), ...[...(data?.top ?? []), ...(data?.below.items ?? [])].filter((x) => !isHiringSoon(x) && !inWindow(x))], [data, within]); // eslint-disable-line react-hooks/exhaustive-deps
  // The owner's choice (off by default): jobs the ad says they can't apply to fold away, counted, with the sentence.
  const real = new Set([...top0, ...below0, ...under0, ...older0].map((x) => x.event_id));
  const withForced = forced.filter((f) => !real.has(f.event_id)).reduce((xs, f) => { const i = xs.findIndex((x) => x.score < f.score); return i < 0 ? [...xs, f] : [...xs.slice(0, i), f, ...xs.slice(i)]; }, top0); // each lands by its score; the api's own order (evidence) is untouched
  const top = withForced.filter((x) => !hb.isBlocked(x)), below = below0.filter((x) => !hb.isBlocked(x)), older = older0.filter((x) => !hb.isBlocked(x));
  const under = under0.filter((x) => !hb.isBlocked(x));
  const cant = [...top0, ...below0, ...older0].filter((x) => hb.isBlocked(x));
  const all = [...top, ...below, ...under, ...older, ...fromLinkedIn(data)];
  // The top pick opens by itself, so the stage and details never ask for a job while the inbox has one. A pick
  // outside the window (or only below the line) still beats an empty stage.
  const anyTop = useMemo(() => data?.top.find((x) => !isHiringSoon(x)) ?? null, [data]);
  // The job that opened by itself stays open when a re-rank gives the list a new #1 (final-4 N7: Why switched
  // from the job being read to whichever rose to the top); a click, or that job leaving the list, moves on.
  const auto = useRef<string | null>(null);
  // A linked job (#/jobs/<id>, #/tailor/<id>, a pasted job) opens even when the list does not show it: under the bar,
  // outside the date window, or folded away (live 07:38: #/jobs/12017f, under the bar, opened the top job instead).
  const linked = useMemo(() => (!selected ? undefined : [...(data?.top ?? []), ...(data?.below.items ?? []), ...(data?.under_bar?.items ?? []),
    ...(data?.older?.items ?? []), ...fromLinkedIn(data), ...forced].find((x) => x.event_id === selected)), [selected, data, forced]);
  // A job the inbox does not list at all opens from its application (live 08:02: a pasted job is in /applications
  // only, so #/tailor/<id> opened the top job). It joins the list as a job shown anyway, with the light event the
  // application carries; the writer and Tailor read the job server side by its id.
  const askedFor = useRef<string | null>(null);
  useEffect(() => {
    if (!selected || !data || linked || askedFor.current === selected) return;
    askedFor.current = selected;
    let gone = false;
    api.applications().then((rows) => {
      const r = rows.find((x) => x.event_id === selected);
      if (gone || !r) return;
      setForced((f) => (f.some((x) => x.event_id === r.event_id) ? f : [{
        event_id: r.event_id, kind: "job", score: 0, threshold: bar, contributions: {}, shown_anyway: true,
        event: r.event, application: { state: r.state, updated_at: r.updated_at, closes_at: r.closes_at ?? null },
      } as unknown as InboxItem, ...f]));
    }, () => {});
    return () => { gone = true; };
  }, [selected, data, linked]); // eslint-disable-line react-hooks/exhaustive-deps
  const natural = all.find((x) => x.event_id === selected) ?? linked ?? (auto.current ? all.find((x) => x.event_id === auto.current) : undefined) ?? top[0] ?? below[0] ?? anyTop ?? null;
  if (!selected) auto.current = natural?.event_id ?? null;
  // A drag keeps the open job; a click still opens another (lib/pin.ts).
  const pinned = useRef<Pin>({ id: null });
  const steering = !!live || liveStretch !== null;
  useEffect(() => { held.set(steering); return () => held.set(false); }, [steering]);
  pinned.current = pinOpen(pinned.current, steering, selected, natural?.event_id ?? null);
  const current = (steering && pinned.current.id ? all.find((x) => x.event_id === pinned.current.id) : null) ?? natural;
  // "How picky" is a rank, not a score (lane jobs' calibrated bars): k = how many of the month's jobs clear the
  // bar. The dial shows the daily rate while dragged and sends only pick_k on release; never a threshold, which
  // would make the bar manual. The bar itself is the api's, shown read-only.
  const [picky, setPicky] = useState<number | null>(null);
  // Kept by id: a row skips renders whose score did not change at 2 dp, so the item it hands over can be a move old;
  // the stage's cards read the re-ranked one.
  const [hoverId, setHoverId] = useState<string | null>(null);
  const setHover = useCallback((it: InboxItem | null) => setHoverId(it?.event_id ?? null), []);
  const hover = hoverId ? all.find((x) => x.event_id === hoverId) ?? null : null;
  // Rows slide to their new place when a dial or the window reorders the list.
  const listRef = useRef<HTMLDivElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const orderKey = top.map((x) => x.event_id).join(",");
  useScrollCue(listRef);
  // When a drag ends, the rows it moved flash once, so the dials read as what re-routes the list (final-3 F9).
  // Animated on the row element itself: no re-render of the memoised rows.
  const restOrder = useRef(orderKey);
  const dragging = useRef(false);
  useEffect(() => {
    if (live) { dragging.current = true; return; }
    const before = restOrder.current.split(",");
    restOrder.current = orderKey;
    if (!dragging.current) return;
    dragging.current = false;
    if (typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    orderKey.split(",").forEach((id, i) => {
      if (!id || before.indexOf(id) === i) return;
      const row = listRef.current?.querySelector<HTMLElement>(`[data-flip="${CSS.escape(id)}"] .delivery-row`);
      // Opacity on the row's ::after only, so the compositor runs it (a background/box-shadow fade repainted every
      // moved row each frame for 0.9 s: 50 ms frames after release at 6x).
      if (typeof row?.animate === "function") row.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 900, easing: "ease-out", pseudoElement: "::after" });
    });
  }, [live, orderKey]); // eslint-disable-line react-hooks/exhaustive-deps
  // The selected job stays in view inside the list's own scroller (it sat half cut off at the bottom edge).
  // Only the list scrolls: on a phone the page itself must not jump.
  useEffect(() => {
    const box = listRef.current, row = box?.querySelector<HTMLElement>(".delivery-row.is-on");
    if (!box || !row || box.scrollHeight <= box.clientHeight) return;
    const b = box.getBoundingClientRect(), r = row.getBoundingClientRect();
    if (r.top < b.top) box.scrollTop -= b.top - r.top + 8;
    else if (r.bottom > b.bottom) box.scrollTop += r.bottom - b.bottom + 8;
  }, [current?.event_id]);
  // A tick when the drag changes the order (at most every 120 ms), through the existing step sound.
  const ticked = useRef(0);
  useEffect(() => {
    if (!live || performance.now() - ticked.current < 120) return;
    ticked.current = performance.now();
    sounds.step(Math.min(4, 1 + (orderKey.length % 4)), 4, innerWidth / 4);
  }, [orderKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const p = profile.state === "ready" ? profile.data : null;
  const canTailor = !!current?.application && TAILORABLE.has(current.application.state);
  // Lane mail's contract: research the company while the owner dwells on a kept job, so Cover's first word is < 1 s.
  useCompanyResearch(api, canTailor ? current?.event_id : null);
  // The dock shows the pipeline and this job's trip, never a score: it gets the api's own items (looked up by id), so
  // a dial drag, which rescores every item on each move, does not re-render it (lag trace 2026-12-03: the dock's
  // Today's radar was the largest cost per move).
  const byId = useMemo(() => new Map([...(data?.top ?? []), ...(data?.below.items ?? []), ...(data?.under_bar?.items ?? []), ...(data?.older?.items ?? []), ...fromLinkedIn(data), ...forced]
    .map((x) => [x.event_id, x] as const)), [data, forced]);
  // Keyed on which jobs are listed, not their order: a drag reorders the list on every move.
  const dockKey = all.map((x) => x.event_id).sort().join(",");
  const dockItems = useMemo(() => { const ids = new Set(dockKey.split(",")); return [...byId.values()].filter((x) => ids.has(x.event_id)); }, [dockKey, byId]);
  const dockIt = current ? byId.get(current.event_id) ?? current : null;
  const dockLatest = useMemo(() => newestLive(dockItems), [dockItems]);
  // The stage shows Steer (the dials) or Why it fits; Tailor CV and Cover note are the job's actions and open wide over
  // the list (identity layout, owner 2026-12-04). Steer first: the dials are what move the list.
  const [tab, setTab] = useState<Stage>(tabArg ?? "dials");
  const writing = (tab === "tailor" || tab === "cover") && !!current;
  // The writer opens over three frames, each small enough for 16.7 ms at 6x CPU (it was one ~100 ms frame): 0 the wide
  // stage and an empty card, 1 the writer itself, 2 Why's dials. One step per animation frame.
  const [opening, setOpening] = useState(OPEN);
  useEffect(() => {
    if (opening >= OPEN) return;
    const f = requestAnimationFrame(() => setOpening((n) => n + 1));
    return () => cancelAnimationFrame(f);
  }, [opening]);
  // Rows slide to their new place; not while the writer covers the list (it is hidden, and reading every row's
  // slot in the frame the writer opened forced a layout of the new stage: about 40 ms of the open at 6x).
  useFlip(listRef, orderKey, 260, writing);
  const view = useRef<"fit" | "dials">(tabArg === "fit" ? "fit" : "dials");
  if (tab === "fit" || tab === "dials") view.current = tab;
  useScrollCue(stageRef, `${tab}:${current?.event_id}`);
  // Pick the stage tab when a different job opens. A reload (a dial saved, a spoke added) empties the inbox for a
  // moment: that is not a new job, so the tab the owner chose stays.
  const tabNow = useRef(tab);
  tabNow.current = tab;
  const lastJob = useRef<string | null>(null);
  const chose = useRef(false);
  useEffect(() => {
    const id = current?.event_id ?? null;
    if (!id || id === lastJob.current) return;
    const first = lastJob.current === null;
    lastJob.current = id;
    // The first job opens by itself: do not override a tab the owner already picked while it loaded.
    if (first && chose.current) return;
    chose.current = false;
    // A route to a tailoring opens the writer; otherwise the stage keeps the view the owner had (Steer re-ranks the
    // list, which changes the top job under you), and a writer left open on a job that can't be tailored closes.
    if (tabArg) setTab(tabArg);
    else if ((tabNow.current === "tailor" || tabNow.current === "cover") && !canTailor) setTab(view.current);
  }, [current?.event_id]); // eslint-disable-line react-hooks/exhaustive-deps
  // Escape closes the writer back to the list, unless it belongs to something inside: a text field (a letter being
  // pasted), a popover or the writer's Focus mode, an open menu.
  useEffect(() => {
    if (!writing) return;
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      const t = e.target as HTMLElement | null;
      // The writer's knobs too: Esc there leaves the gesture (the scrubber, a held fan), never the writer (final-5 R1).
      if (t?.closest?.("input, textarea, [contenteditable=true], [role=dialog], [aria-expanded=true], .sp-main, .sp-layer") || document.querySelector(".sp-focus, :popover-open")) return;
      setTab(view.current);
    };
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [writing]);
  // First run: an empty inbox right after the upload. Show the fill's counts and look again every 6 s, up to 20 times.
  const empty = !!data && all.length === 0 && !anyTop;
  const fill = empty ? p?.fill_stats ?? null : null;
  // The first fill streams: jobs that arrive after an empty inbox land one by one, each with the arrival cue,
  // and the "picked" count ticks up with them.
  const filling = useRef(false);
  if (empty) filling.current = true;
  const [landed, setLanded] = useState(0);
  const wantMore = filling.current && !!p?.fill_stats && top.length < p.fill_stats.picked;
  useEffect(() => {
    if (!filling.current || landed >= top.length) return;
    const t = window.setTimeout(() => { const it = top[landed]; if (it) sounds.jobArrived(it.score, innerWidth / 4); setLanded((n) => n + 1); }, 320);
    return () => window.clearTimeout(t);
  }, [landed, top]); // eslint-disable-line react-hooks/exhaustive-deps
  const topShown = filling.current ? top.slice(0, landed) : top;
  // The dock's You is what the list counts as picked today (a string, so a drag that reorders the list doesn't
  // re-render the dock).
  // Bumped on each dial release: the Live dock sends today's picks through router, matcher, You once (final-4 N6).
  const [steered, setSteered] = useState(0);
  const pickedKey = topShown.filter((x) => !isHiringSoon(x)).map((x) => x.event_id).sort().join(",");
  const polls = useRef(0);
  useEffect(() => {
    if (!(empty || wantMore) || polls.current >= 20) return;
    const t = window.setTimeout(() => { polls.current += 1; reload(); reloadProfile(); }, 6000);
    return () => window.clearTimeout(t);
  }, [empty, wantMore, data]); // eslint-disable-line react-hooks/exhaustive-deps
  // Stable, so a memoised row skips a render when only the dials moved.
  const select = useCallback((id: string) => {
    navigate("jobs", id);
    // On a phone the details (Keep, Skip, Mark applied) sit below the list: bring them up.
    if (innerWidth < 900) window.setTimeout(() => document.querySelector(".a-details")?.scrollIntoView({ block: "start", behavior: "smooth" }), 60);
  }, []);
  // A job that appears in today's picks after the first load has arrived: its cue's pitch is its score.
  const known = useRef<Set<string> | null>(null);
  useEffect(() => {
    if (!data) return;
    const ids = new Set(data.top.map((x) => x.event_id));
    if (known.current && !filling.current) for (const x of data.top) if (!isHiringSoon(x) && !known.current.has(x.event_id)) { sounds.jobArrived(x.score, innerWidth / 4); break; }
    known.current = ids;
  }, [data]);

  // JR-59: "wrong industry" and "pay too low" skip the job (reason: other), say why to the labelled set (POST /labels), and offer one tap on from there.
  // Rank moves while steering (jobs-redesign: deltas beside the chart, a +2/−1 chip on the row for 1 s). `start` is
  // the order before the drag; each order change gives the rows it moved a chip, keyed so it replays.
  const snd = useSteerSound();
  const dragStart = useRef<string[] | null>(null);
  const prevOrder = useRef<string[]>(orderKey.split(","));
  useEffect(() => {
    const now = orderKey.split(",");
    const was = prevOrder.current;
    prevOrder.current = now;
    if (!steering) { dragStart.current = null; return; }
    if (!dragStart.current) dragStart.current = was;
    // Written into each moved row's chip slot, not React state: a state change here re-rendered the whole page on
    // every reorder of a drag. Restarting the CSS animation replays the 1 s chip.
    const pos = new Map(was.map((id, j) => [id, j]));
    now.forEach((id, i) => {
      const j = pos.get(id);
      if (j === undefined || j === i) return;
      const el = listRef.current?.querySelector<HTMLElement>(`[data-flip="${CSS.escape(id)}"] .rank-slot`);
      if (!el) return;
      el.textContent = j > i ? `+${j - i}` : `−${i - j}`;
      el.className = `rank-slot rank-chip ${j > i ? "up" : "down"}`;
      // Web Animations, so replaying it never forces a layout (restarting a CSS animation by reflow cost a 156 ms
      // layout at 6x). Reduced motion: shown, then cleared after the same second.
      for (const a of el.getAnimations?.() ?? []) a.cancel();
      if (typeof el.animate === "function" && !matchMedia?.("(prefers-reduced-motion: reduce)").matches) {
        el.animate([{ opacity: 0 }, { opacity: 1, offset: 0.15 }, { opacity: 1, offset: 0.8 }, { opacity: 0 }], { duration: 1000, easing: "ease-out", fill: "forwards" });
      } else window.setTimeout(() => { el.textContent = ""; }, 1000);
    });
  }, [orderKey, steering]); // eslint-disable-line react-hooks/exhaustive-deps
  const moves = useMemo(() => {
    const start = dragStart.current;
    if (!steering || !start) return [];
    return top.map((x, i) => ({ id: x.event_id, title: x.event.title, from: start.indexOf(x.event_id), to: i }))
      .filter((m) => m.from >= 0 && m.from !== m.to).sort((a, b) => Math.abs(b.from - b.to) - Math.abs(a.from - a.to)).slice(0, 3);
  }, [orderKey, steering]); // eslint-disable-line react-hooks/exhaustive-deps
  const skipWith = async (it: InboxItem, r: SkipReason | ExtraSkip) => {
    if (r !== "wrong_industry" && r !== "pay_too_low") { void act(it, "skipped", r); return; }
    if (!(await act(it, "skipped", "other"))) return;
    void api.label(it.event_id, r).catch(() => {});
    const co = it.event.company?.name ?? "";
    setSaid({ text: `Skipped ${it.event.title}: ${r === "wrong_industry" ? "wrong industry" : "pay too low"}.`, undo: () => void act(it, "new"),
      more: r === "wrong_industry" && co
        ? { ask: `Fold away more like it?`, label: `Avoid “${co.slice(0, 40)}”`, run: () => void api.addAvoid(co.slice(0, 40)).then(async () => { setProfile(await api.getProfile()); reload(); setSaid({ text: `Avoiding ${co}. Change it under What you want on Profile.` }); }, (e) => setErr(e instanceof Error ? e.message : "Couldn't add it.")) }
        : r === "pay_too_low" ? { ask: "Want pay to lead?", label: "Sort Search by pay", run: () => { try { localStorage.setItem("wl.jobs.sort", "pay"); } catch { /* private mode */ } location.hash = "#/search"; } } : undefined });
  };
  const act = async (it: InboxItem, state: "shortlist" | "skipped" | "new" | "applied", reason?: SkipReason): Promise<boolean> => {
    if (!data) return false;
    setBusy(it.event_id); setErr(null);
    try {
      const a = await api.setApplication(it.event_id, { state, ...(reason ? { skip_reason: reason } : {}) });
      const patch = (xs: InboxItem[]) => xs.map((x) => (x.event_id === it.event_id ? { ...x, application: a } : x));
      if (state === "skipped") {
        // Skipped jobs leave the list at once; Undo puts them back where they were.
        setInbox({ ...data, top: data.top.filter((x) => x.event_id !== it.event_id), below: { count: data.below.count, items: data.below.items.filter((x) => x.event_id !== it.event_id) } });
        setSaid({ text: `Skipped ${it.event.title}: ${SKIP_LABEL[reason ?? "other"]}.`, undo: () => void act(it, "new") });
      } else if (state === "applied") {
        setInbox({ top: patch(data.top), below: { count: data.below.count, items: patch(data.below.items) } });
        setSaid({ text: `Marked ${it.event.title} as applied.` });
      } else if (state === "new") {
        setSaid({ text: `${it.event.title} is back in your inbox.` });
        reload();
      } else {
        setInbox({ top: patch(data.top), below: { count: data.below.count, items: patch(data.below.items) } });
        setSaid({ text: `Kept ${it.event.title}. Tailored bullets are being written for it.` });
      }
      return true;
    } catch (e) {
      setErr(e instanceof Error ? e.message : "That didn't save.");
      return false;
    } finally { setBusy(null); }
  };
  const unwatch = async (it: InboxItem) => {
    const co = it.company ?? it.event.company;
    if (!co || !data) return;
    setBusy(it.event_id); setErr(null);
    try {
      await api.unwatchCompany(co.id);
      const keep = (xs: InboxItem[]) => xs.filter((x) => !(isHiringSoon(x) && (x.company ?? x.event.company)?.id === co.id));
      setInbox({ top: keep(data.top), below: { count: data.below.count, items: keep(data.below.items) } });
      setSaid({ text: `Stopped watching ${co.name}.` });
    } catch (e) { setErr(e instanceof Error ? e.message : "That didn't save."); }
    finally { setBusy(null); }
  };
  // JR-64: Tailor CV and Cover note are never disabled. On a job that isn't kept yet, the click keeps it and opens the
  // tab, which shows the loader until the application exists.
  const [keeping, setKeeping] = useState(false);
  // Why's middle (final-4 N5/N4): the selected job's cover preview (lane mail's), which opens the writer. Not while
  // the writer is open, and not on a phone (Why is a drawer there).
  const coverFor = (compact: boolean) => current && !writing ? (
    <div className="hide-phone"><CoverPreview eventId={current.event_id} job={current.event} compact={compact} onOpen={() => openTab("cover")} /></div>
  ) : null;
  // The overview's card (QA 1530: the typed frame read as faint, cut-off text): what the writer does, the letter's
  // opening, and a grow into the stage on open.
  const coverSlot = current && !writing ? <div className="hide-phone"><CoverCard eventId={current.event_id} job={current.event} onOpen={() => openTab("cover")} /></div> : null;
  const openTab = (t: Stage) => {
    chose.current = true;
    if (t !== tab) { if (t === "cover" || t === "tailor") snd.writer(innerWidth / 2); else snd.tab(t === "dials" ? 0 : 1, innerWidth / 2); }
    if ((t === "cover" || t === "tailor") && t !== tab) setOpening(0);
    setTab(t);
    if ((t === "tailor" || t === "cover") && current && !canTailor && !keeping) {
      setKeeping(true);
      void act(current, "shortlist").then((ok) => { if (ok) setTab(t); }).finally(() => setKeeping(false));
    }
  };
  const patchProfile = async (b: { weights?: Weights; stretch?: number; rules?: Rules; pick_k?: number }) => {
    if (b.weights || b.stretch !== undefined) setSaving(b.stretch !== undefined ? "stretch" : "weights");
    try { const r = await api.patchProfile(b); setProfile(r.profile); reload(); reloadActivity(); }
    catch (e) { setSaving(null); setErr(e instanceof Error ? `Not saved: ${e.message}` : "Not saved"); }
    finally { setLive(null); }
  };
  // A new spoke starts at +0.25 (a phrase at +0.5 replaced the whole top 10 for the owner), keeping the other weights.
  const addSpoke = async (label: string) => {
    const { spoke } = await api.addSpoke(label);
    snd.added(innerWidth / 2);
    await patchProfile({ weights: { ...(p?.weights ?? {}), [spoke.id]: NEW_SPOKE_WEIGHT } });
    reloadProfile(); reload();
  };
  const removeSpoke = async (id: string) => {
    try { await api.removeSpoke(id); snd.removed(innerWidth / 2); reloadProfile(); reload(); } catch (e) { setErr(e instanceof Error ? e.message : "Couldn't remove it."); }
  };

  // First visit: the Write note label shines twice, once (jobs-design.md: the entry should read as a promise).
  const [shine] = useState(() => { try { return !localStorage.getItem("wl.shine.write"); } catch { return false; } });
  useEffect(() => { try { localStorage.setItem("wl.shine.write", "1"); } catch { /* private mode */ } }, []);
  // J/K through the list, 1/2/3 the stage, ? the sheet (not while typing or writing).
  const [keysOpen, setKeysOpen] = useState(false);
  useJobKeys({
    off: writing, ids: [...topShown, ...(fold ? below : [])].map((x) => x.event_id), current: current?.event_id ?? null,
    onSelect: select, onTab: (n) => openTab((["dials", "fit", "cover"] as const)[n]), onKeys: () => setKeysOpen((v) => !v),
  });
  if (profile.state === "error") return <ProfileError load={profile} />;

  return (
    <div className={`bench jobs${writing ? " writing" : ""}`}>
      <Panel area="a-list" title="Today" titleId="today-title"
        note={<><Help label="Today">New jobs that fit your CV and your rules, best match first. Keep the ones you want to apply to.</Help>{/* A dot that takes no width, so "+ Add a job" never moves (final-4 N7); the words are for screen readers. */}
          {saving && <span className="rerank-dot" role="status" data-testid="rerank-status" title="Re-ranking"><span className="sr-only">Re-ranking…</span></span>}</>}
        actions={<a className="btn ghost t-tab" href={href("capture")}><Plus />Add a job</a>}>
        <SampleLine />
        <div className="flex flex-col gap-2 border-b px-4 py-3" style={{ borderColor: "var(--line-soft)" }}>
          <button type="button" id="today-filters-toggle" className="group-row-btn t-tab -mx-4 -my-1 text-left" style={{ width: "calc(100% + 2rem)" }} aria-expanded={filtersOpen} aria-controls="today-filters" onClick={() => setFiltersOpen(!filtersOpen)}>
            <span aria-hidden="true" className={`inline-block transition-transform ${filtersOpen ? "rotate-90" : ""}`}>›</span> Filters
            <span className="t-meta ml-1 min-w-0 truncate normal-case tracking-normal">{filterSummary(WITHIN_LABEL[within], p?.rules?.role_types ?? [], (p?.own_spokes ?? []).length)}</span>
          </button>
          <div id="today-filters" hidden={!filtersOpen} className="flex flex-col gap-2">
          <Segment label="Posted within" value={within} onChange={(v) => setWithin(v as Within)}
            items={(Object.keys(WITHIN) as Within[]).map((w) => ({ value: w, label: WITHIN_LABEL[w] }))} />
          <RoleChips label="Role types" value={p?.rules?.role_types ?? []} disabled={!p}
            onChange={(v) => void patchProfile({ rules: { ...p?.rules, role_types: v } })} />
          <HideBlockedToggle on={hb.hide} onChange={hb.set} />
          <SpokeChips own={p?.own_spokes ?? []} disabled={!p} onAdd={addSpoke} onRemove={removeSpoke} preview={(l) => api.previewSpoke(l)} />
          {p && (
            <div className="flex flex-col gap-1">
              <PickyDial p={p} picky={picky} setPicky={setPicky} disabled={!data} onSave={(b) => patchProfile(b)} />
            </div>
          )}
          </div>
          {data && <p className="t-meta m-0" aria-live="polite"><span className="t-num text-ink-strong"><Figure value={topShown.length} decimals={0} /></span>/{p?.daily_cap ?? 8} picked today</p>}
        </div>
        {wantMore && p?.fill_stats && <div className="px-4 pt-3"><FillCounts fill={p.fill_stats} /></div>}
        <p role="status" className="t-meta m-0 px-4 empty:hidden">
          {said && <>{said.text} {said.undo && <button type="button" className="linkbtn" onClick={() => { const u = said.undo!; setSaid(null); u(); }}>Undo</button>}{said.more && <> {said.more.ask} <button type="button" className="linkbtn" onClick={() => { const r = said.more!.run; setSaid(null); r(); }}>{said.more.label}</button></>}</>}
        </p>
        {err && <p role="alert" className="t-meta m-0 px-4 text-fault">{err}</p>}
        <div className="scroll scroll-cue flex-1" ref={listRef}>
          {inbox.state === "loading" && <p className="t-meta m-0 p-4">Loading your inbox.</p>}
          {inbox.state === "error" && <p role="alert" className="t-body m-0 p-4 text-fault">Couldn't load the inbox: {inbox.message}</p>}
          {data && top.length === 0 && <p className="t-body m-0 p-4">Nothing fits your rules from the last {WITHIN_LABEL[within]}. Pick a longer window above, loosen the role types, or <a href={href("capture")}>add a job you found</a>.</p>}
          <ol className="m-0 list-none p-0" aria-label="Picked for you">
            {topShown.map((it) => <JobRow key={it.event_id} it={it} on={current?.event_id === it.event_id} onSelect={select} onHover={setHover} />)}
          </ol>
          {soon.length > 0 && (
            <ul className="m-0 list-none p-0" aria-label="Likely hiring soon">
              {soon.map((it) => <SoonRow key={it.event_id} it={it} onUnwatch={() => void unwatch(it)} busy={busy === it.event_id} />)}
            </ul>
          )}
          {below.length > 0 && (
            <>
              <button type="button" className="group-row-btn t-tab" aria-expanded={fold} aria-controls="below-line" onClick={() => setFold(!fold)}>
                <span aria-hidden="true" className={`inline-block transition-transform ${fold ? "rotate-90" : ""}`}>›</span> Below the line ({below.length})
              </button>
              {fold && (
                <ol id="below-line" className="m-0 list-none p-0" aria-label="Below the line">
                  {below.map((it) => <JobRow key={it.event_id} it={it} on={current?.event_id === it.event_id} onSelect={select} onHover={setHover} below />)}
                </ol>
              )}
            </>
          )}
          {under.length > 0 && (
            <>
              <button type="button" className="group-row-btn t-tab" aria-expanded={underFold} aria-controls="under-bar" onClick={() => setUnderFold(!underFold)}>
                <span aria-hidden="true" className={`inline-block transition-transform ${underFold ? "rotate-90" : ""}`}>›</span> Below your bar ({under.length})
              </button>
              {underFold && (
                <ol id="under-bar" className="m-0 list-none p-0" aria-label="Below your bar">
                  {under.map((it) => <JobRow key={it.event_id} it={it} on={current?.event_id === it.event_id} onSelect={select} onHover={setHover} below />)}
                </ol>
              )}
            </>
          )}
          {older.length > 0 && (
            <>
              <button type="button" className="group-row-btn t-tab" aria-expanded={oldFold} aria-controls="older-open" onClick={() => setOldFold(!oldFold)}>
                <span aria-hidden="true" className={`inline-block transition-transform ${oldFold ? "rotate-90" : ""}`}>›</span> Older, still open ({older.length})
              </button>
              {oldFold && (
                <ol id="older-open" className="m-0 list-none p-0" aria-label="Older, still open">
                  {older.map((it) => <JobRow key={it.event_id} it={it} on={current?.event_id === it.event_id} onSelect={select} onHover={setHover} below />)}
                </ol>
              )}
            </>
          )}
          <HiddenBy by={data?.hidden_by} />
          <CantApply items={cant.map((x) => ({ event_id: x.event_id, title: x.event.title, company: x.event.company, eligibility: x.eligibility }))} onShow={hb.show} />
          <FromLinkedIn items={fromLinkedIn(data)} current={current?.event_id} onSelect={select} onHover={setHover} />
        </div>
      </Panel>

      <section aria-label="Job stage" className="panel a-stage relative overflow-hidden">
        <div className="relative flex min-h-0 flex-1 flex-col bg-stage">
          <IsoGrid />
          <div className="relative z-[1] flex flex-wrap items-center gap-3 p-3">
            {writing
              ? <button type="button" className="btn icon" aria-label="Close and show the list" title="Close (Esc)" onClick={() => setTab(view.current)}><Close /></button>
              : <Tabs<"fit" | "dials"> idPrefix="jobstage" label="Stage view" value={tab === "fit" ? "fit" : "dials"} onChange={(t) => openTab(t)}
                  tabs={[{ id: "dials", label: "Steer" }, { id: "fit", label: "Why it fits" }]} />}
            {/* What the view is for, behind "?": the owner asked for far less text on the stage. */}
            <span data-testid="stage-hint"><Help label={STAGE_LABEL[tab]}>{STAGE_HINT[tab]}</Help></span>
            {current && (
              <p className="t-meta m-0 min-w-0 flex-1 truncate">
                <a href={current.event.apply_url || current.event.url} target="_blank" rel="noreferrer" className="font-semibold">{current.event.title}</a>
                {" "}· {current.event.company?.name}
              </p>
            )}
            {/* The job's actions: the writer first. On a job not kept yet the click keeps it (JR-64). */}
            {current && (
              <div role="group" aria-label="Write for this job" className="write-acts hide-phone ml-auto flex flex-none items-center gap-2">
                <button type="button" className={`btn t-tab ${tab === "cover" || tab === "tailor" ? "" : "primary"}`} aria-pressed={tab === "cover"} onClick={() => openTab("cover")}><ShinyText on={shine}>Write note</ShinyText></button>
                {/* QA final P0 4: inside a writer its own step action is the one filled button. */}
                <button type="button" className="btn ghost t-tab" aria-pressed={tab === "tailor"} onClick={() => openTab("tailor")}>Tailor CV</button>
              </div>
            )}
          </div>
          <div {...(writing ? {} : tabPanelProps("jobstage", tab))} ref={stageRef} tabIndex={0} className={`stage-body scroll scroll-cue relative z-[1] min-h-0 flex-1 px-4 pb-4${writing ? " is-writing" : ""}`}>
            {(tab === "tailor" || tab === "cover") && current && !canTailor ? (
              <div className="hide-phone flex flex-col items-start gap-2 p-2" role="status">
                {keeping ? <Working status="working" label="Keeping this job and writing your tailored bullets…" showTimer={false} />
                  : <><p className="t-body m-0 text-fault">{err ?? "This job isn't kept yet."}</p><button type="button" className="btn t-tab" onClick={() => openTab(tab)}>Keep and tailor</button></>}
              </div>
            ) : null}
            {tab === "tailor" || tab === "cover" ? <p className="show-phone t-body m-0 border bg-panel p-3" style={{ borderColor: "var(--line)" }}>Tailoring, the PDF and the cover note need a bigger screen. Open Wavelength on your laptop for them. Keep, Skip and Mark applied work here.</p> : null}
            {(tab === "tailor" || tab === "cover") && current && !canTailor ? null
              : !current || tab === "dials" ? <div className="relative h-full min-h-[360px]"><IdleStage weights={live ?? p?.weights ?? {}} hovered={hover} fill={!current ? fill : null} own={p?.own_spokes} moves={moves} sound={snd} onChange={setLive} onCommit={(w) => { setSteered((n) => n + 1); void patchProfile({ weights: w }); }} onAddSpoke={addSpoke} onRemoveSpoke={removeSpoke} />{coverSlot && <div className="stage-cover">{coverFor(true)}</div>}</div>
              : tab === "cover" && canTailor && opening < 1 ? <div className="hide-phone flex min-h-full flex-col"><div className="cover-col w-full"><div className="cover-note mx-auto w-full"><div className="sp sp-shell" aria-busy="true" /></div></div></div>
              : tab === "cover" && canTailor ? <div className="hide-phone flex min-h-full flex-col"><CoverNote key={current.event_id} eventId={current.event_id} title={current.event.title} job={current.event} /></div>
              : tab === "tailor" && canTailor ? <div className="hide-phone h-full"><TailorEditor key={current.event_id} onApplied={reload} eventId={current.event_id} title={current.event.title} bullets={p?.bullets ?? []}
                  requirements={current.event.requirements ?? current.requirement_fit?.map((f) => f.requirement) ?? []} /></div>
              : <FitMap it={current} bullets={p?.bullets ?? []} market={market.state === "ready" ? market.data : null} />}
          </div>
        </div>
      </section>

      <WhyJob it={current} profile={p} busy={!!current && busy === current.event_id}
        onKeep={() => { if (!current) return; snd.keep(innerWidth - 160); void act(current, "shortlist"); }} onApplied={() => current && void act(current, "applied")} onSkip={(r) => { if (!current) return; snd.skip(innerWidth - 160); void skipWith(current, r); }}
        onWeights={(w) => { setSteered((n) => n + 1); void patchProfile({ weights: w }); }} onLive={setLive} live={live} onStretch={(v) => void patchProfile({ stretch: v })} onLiveStretch={setLiveStretch} stretchPending={saving === "stretch"} steering={!current || tab === "dials" || (writing && opening < 2)} tailoring={tab === "tailor" && canTailor}
        preview={coverSlot} />

      <JobsTour ready={!!data && !!p} />
      {keysOpen && <KeysSheet onClose={() => setKeysOpen(false)} />}

      <StillDock items={dockItems} picked={pickedKey} steered={steered} latestLive={dockLatest} it={dockIt} activity={activity} sample={sample} ready={all.filter((x) => x.application?.state === "ready").length} profile={p} />

    </div>
  );
}

/** TripDock re-rendered only when what it shows changes (its props are kept stable across a drag above). */
const StillDock = memo(TripDock);

/** "reached you in M" from hop times (ingest's first sight to the delivery); null when it wasn't a live delivery.
 *  The card's top line already says how old the job is (final-3 F14: "first seen 7 h ago" repeated it). */
export function freshness(it: InboxItem): string | null {
  const seen = it.hops?.published, got = it.hops?.delivered;
  if (!seen || !got || it.replayed) return null;
  const took = Date.parse(got) - Date.parse(seen);
  if (!Number.isFinite(took) || took < 0) return null;
  const span = (ms: number) => (ms < 60e3 ? `${(ms / 1000).toFixed(1)} s` : ms < 3600e3 ? `${Math.round(ms / 60e3)} min` : `${Math.round(ms / 3600e3)} h`);
  return `reached you in ${span(took)}`;
}

/** A watched company whose signals line up: not a job, so no score; the evidence is one click away. */
function SoonRow({ it, onUnwatch, busy }: { it: InboxItem; onUnwatch(): void; busy: boolean }) {
  const co = it.company ?? it.event.company;
  const signals = it.signals ?? [];
  const types = [...new Set(signals.map((x) => x.type))];
  return (
    <li className="border-b px-4 py-3" style={{ borderColor: "var(--line-soft)", background: "var(--tint)" }}>
      <span className="t-eyebrow block">Likely hiring soon</span>
      <span className="t-body mt-1 block font-semibold text-ink-strong">{co?.name}</span>
      <ul className="m-0 mt-1 flex list-none flex-wrap gap-1 p-0" aria-label={`Signals for ${co?.name}`}>
        {types.map((t) => <li key={t} className="pill below t-label">{SIGNAL_LABEL[t] ?? t}</li>)}
      </ul>
      <ul className="m-0 mt-2 flex list-none flex-col gap-1 p-0" aria-label={`Evidence for ${co?.name}`}>
        {signals.map((x, i) => (
          <li key={i} className="t-meta">
            <a href={x.evidence_url} target="_blank" rel="noreferrer">{SIGNAL_LABEL[x.type] ?? x.type}: {x.source}</a> · {age(x.at)}
          </li>
        ))}
      </ul>
      <button type="button" className="btn ghost t-tab mt-2" onClick={onUnwatch} disabled={busy}>Unwatch {co?.name}</button>
    </li>
  );
}

// A row draws its score to 2 dp and never its contributions: a drag, which rescores every job (new objects) each frame,
// re-renders only the rows whose shown score moved (lag trace 2026-12-03: the list render was the long task left).
type RowProps = { it: InboxItem; on: boolean; onSelect(id: string): void; onHover?(it: InboxItem | null): void; below?: boolean };
export function sameRow(a: RowProps, b: RowProps): boolean {
  if (a.on !== b.on || a.below !== b.below || a.onSelect !== b.onSelect || a.onHover !== b.onHover) return false;
  if (a.it === b.it) return true;
  if (a.it.score.toFixed(2) !== b.it.score.toFixed(2)) return false;
  if (dialLift(a.it.contributions)?.name !== dialLift(b.it.contributions)?.name) return false;
  const ka = Object.keys(a.it) as (keyof InboxItem)[];
  return ka.length === Object.keys(b.it).length && ka.every((k) => k === "score" || k === "contributions" || a.it[k] === b.it[k]);
}
const JobRow = memo(function JobRow({ it, on, onSelect, onHover, below }: RowProps) {
  const fits = it.requirement_fit ?? [];
  const st = it.application?.state;
  const closes = it.event.closes_at ? daysLeft(it.event.closes_at) : null;
  const fresh = freshness(it);
  const met = fits.filter((f) => f.score >= 0.6).length;
  const lift = dialLift(it.contributions);
  // One spoken sentence for the card (impeccable #23: its text ran together as "FLFerrous Labs3 h ago…").
  const name = [
    `${it.event.title} at ${it.event.company?.name ?? "an unknown company"}`,
    `${MATCH_TEXT[matchLevel(it.score, it.threshold)]} match, ${it.score.toFixed(2)}`,
    fits.length ? `${met} of ${fits.length} requirements met` : "",
    lift ? `lifted by ${lift.name}` : "",
    `posted ${age(it.event.published_at)}`,
    st && st !== "new" && st !== "skipped" ? (st === "shortlist" ? "kept" : (STATE_LABEL[st] ?? st).toLowerCase()) : "",
    closes !== null && closes <= 3 ? (closes <= 0 ? "closes today" : `${closes} days left`) : "",
    below ? (it.score >= it.threshold ? "over the daily cap" : "below the bar") : "",
  ].filter(Boolean).join(", ");
  return (
    <li data-flip={it.event_id} className="border-b" style={{ borderColor: "var(--line-soft)" }} onMouseEnter={() => onHover?.(it)} onMouseLeave={() => onHover?.(null)}>
      <button type="button" aria-pressed={on} aria-label={name} onFocus={() => onHover?.(it)} onBlur={() => onHover?.(null)} onClick={() => onSelect(it.event_id)} className={`delivery-row block w-full border-0 px-4 py-3 text-left ${on ? "is-on" : ""}`}>
        <span className="t-meta flex items-center gap-2"><CompanyMark name={it.event.company?.name ?? "?"} logo={it.event.company?.logo} size={20} /><span className="font-semibold text-ink">{it.event.company?.name}</span><span>{age(it.event.published_at)}</span></span>
        {fresh && <span className="row-fresh t-meta block">{fresh}</span>}
        <span className="t-body clamp-2 mt-1 font-semibold text-ink-strong">{it.event.title}</span>
        <span className="mt-1 flex flex-wrap items-center gap-2">
          <span className={`t-data ${it.score >= it.threshold ? "text-match-text" : "text-soft"}`}>{it.score.toFixed(2)}</span>
          {/* A drag's rank move (+2, −1) for 1 s, written by the page straight into this slot. */}
          <span className="rank-slot" aria-hidden="true" />
          {fits.length > 0 && <span className="fitbar" aria-label={`${fits.filter((f) => f.score >= 0.6).length} of ${fits.length} requirements met`}>{fits.map((f, i) => <span key={i} className={f.score >= 0.6 ? "is-met" : ""} />)}</span>}
          {/* final-3 F14: on every card only match, eligibility, deadline and the owner's own state; the rest, and
              the notes, on the selected card (the name above still speaks all of it). */}
          <MatchBadge score={it.score} bar={it.threshold} />
          {/* Radar v2: which dial lifted this job; the dials only add, so it is exactly that dial's part of the score. */}
          {lift && <span className="pill match t-label" data-testid="dial-lift" title={`${lift.name} added +${lift.value.toFixed(2)}`}>{lift.name} +</span>}
          {(it as { shown_anyway?: boolean }).shown_anyway && <span className="pill below t-eyebrow">Shown anyway</span>}
          <BandBadge e={it.eligibility} />
          {closes !== null && closes <= 3 && <span className="pill warn t-label">{closes <= 0 ? "Closes today" : `${closes} d left`}</span>}
          {st && st !== "new" && st !== "skipped" && <span className="pill match t-label">{st === "shortlist" ? "Kept" : STATE_LABEL[st]}</span>}
          {it.replayed && <span className="pill below t-label" title="Delivered by the 7-day replay after your first CV upload">Replayed</span>}
          {on && <><RoleBadge title={it.event.title} seniority={it.event.seniority} /><CompanyChip id={it.event.company?.id} /><SourceMark source={it.event.source} compact /></>}
          {below && <span className="t-meta">{it.score >= it.threshold ? "over the daily cap" : "below the bar"}</span>}
        </span>
        {on && <VerdictNotes verdict={it.verdict} />}
      </button>
    </li>
  );
}, sameRow);

/** The folded filters' one-line summary: "30 days · all types · 2 interests" (the count is on the line below). */
export function filterSummary(within: string, roles: string[], interests: number): string {
  const parts = [within, roles.length ? roles.map((r) => ROLE_LABEL[r as RoleType] ?? r).join(", ") : "all types"];
  if (interests) parts.push(`${interests} interest${interests === 1 ? "" : "s"}`);
  return parts.join(" · ");
}

type Stage = "fit" | "tailor" | "cover" | "dials";
/** The staged open's last step (see `opening`). */
const OPEN = 2;
const STAGE_LABEL: Record<Stage, string> = { fit: "Why it fits", dials: "Steer", tailor: "Tailor CV", cover: "Cover note" };
/** What each stage tab is for, behind its "?". */
const STAGE_HINT: Record<Stage, string> = {
  fit: "Which of your bullets and skills match each requirement of this job.",
  dials: "Drag a dial out to lean toward it; the list re-ranks as you move.",
  tailor: "Move each bullet's dial from Me toward Job, then get a PDF.",
  cover: "Write it live.",
};

/** The most recently delivered job that has a live route (first-fill jobs have none). */
function newestLive(xs: InboxItem[]): InboxItem | null {
  let best: InboxItem | null = null;
  for (const x of xs) {
    if (x.replayed || !((x as unknown as { route?: { calls?: unknown[] } }).route?.calls?.length)) continue;
    if (!best || Date.parse(x.hops?.delivered ?? "") > Date.parse(best.hops?.delivered ?? "")) best = x;
  }
  return best;
}
