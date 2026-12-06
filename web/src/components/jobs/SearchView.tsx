import { memo, startTransition, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useClickCue } from "../../lib/sound/useClickCue";
import { CoverageLine } from "./CoverageLine";
import { RoleFamilies } from "./RoleFamilies";
import { aimOf } from "../../lib/aim";
import { HiddenBy } from "./HiddenBy";
import { BandBadge, CantApply, HideBlockedToggle, useHideBlocked, VerdictNotes } from "./Eligibility";
import { useFlip } from "../../lib/flip";
import { sounds } from "../../lib/sound/sounds";
import { basisOf, dialConcepts, rerankHits } from "../../lib/live";
import { age, num, postedKnown, useLoad } from "../../lib/jobs";
import { type Activity, type Judged, type Market, type MarketNext, type MarketScope, type MarketSkill, type SearchHit, type SearchRead, type SearchResult, type SourceSweep } from "../../lib/jobtypes";
import type { Weights } from "../../lib/types";
import { Figure, Segment } from "../bits";
import { FitRadar } from "../FitRadar";
import { External, Eye, SearchIcon } from "../shell/Icons";
import { IsoGrid, Panel, SampleNote, Tabs, tabPanelProps } from "../shell/Panel";
import { BaselinesTab } from "../baselines/BaselinesTab";
import { ProfileError, SampleLine, useJobs } from "./JobRadar";
import { CompanyChip } from "./CompanyChip";
import { WhatIfPanel } from "../whatif/WhatIfPanel";
import { NextSkills } from "../whatif/NextSkills";
import { SearchError, SearchProgress, SkeletonRows } from "./SearchProgress";
import { RoleChips } from "./RoleChips";
import { clock, getCached, newSince, putCached, searchKey } from "../../lib/searchcache";
import { CompanyMark, MatchBadge, RoleBadge, SourceMark } from "../bits/CompanyMark";
import type { RoleType } from "../../lib/roletype";
import { FIT_BAR, fitScore, fitWords } from "../../lib/fit";
import type { SearchChip, SearchReadAnswer } from "../../lib/jobsapi";

// Windows on each posting's own date (JR-44); the api reads 30 days of arrivals for any of them.
const DAYS = ["3", "7", "14", "30"] as const;
type SortBy = "score" | "newest" | "pay";
/** Newest posting first; postings with no usable date go last, best score first among them. */
export function sortHits(hits: SearchHit[], by: SortBy): SearchHit[] {
  if (by === "score" || by === "pay") return hits; // pay is ordered by the api (POST /search sort=pay)
  const t = (h: SearchHit) => (postedKnown(h.published_at) ? Date.parse(h.published_at) : -Infinity);
  return [...hits].sort((a, b) => t(b) - t(a) || b.score - a.score);
}
type StageTab = "results" | "dials" | "more";
/** A reading of the query. `role` is the role word the api read (search v3): a guess that lists other roles last until
 *  it is kept, when they are left out. */
type Chip = Omit<SearchChip, "kind"> & { kind: SearchChip["kind"] | "role" };
/** What the api adds to a search for the query itself: the level it named (role_type), how many jobs were another role
 *  (unrelated), and each row's query words found in its title (matched). */
/** A learned role family (search v4 Part 2): its name, commonest titles and open jobs. */
type FamilyRead = { name: string; top?: string[]; jobs: number };
type QueryRead = { read?: { role_type?: RoleType; role_also?: string[]; role_family?: FamilyRead; emerging?: FamilyRead[]; chips?: Chip[]; note?: string }; unrelated?: number; hidden_role?: number };
/** What the role chip also covers: its synonyms, then its learned family's commonest titles, each once and never the
 *  role itself. */
function roleAlso(read: QueryRead["read"], role?: string): string[] {
  const seen = new Set([role ?? ""]);
  return [...(read?.role_also ?? []), ...(read?.role_family?.top ?? [])].filter((x) => !seen.has(x) && !!seen.add(x));
}
/** How long typing pauses before the box's reading is asked for: shorter than a search, it costs no embedding. */
export const READ_PAUSE_MS = 80;
/** How many of the role's synonym titles the role chip names before "+N". */
const ALSO_SHOWN = 3;
const CHIP_LABEL: Record<Chip["kind"], string> = { company: "at", city: "in", country: "in", work_mode: "", role_type: "level", role: "role" };

/** The query's readings as chips. A guess (inferred) can be confirmed, making it a hard filter; any reading can be
 *  removed. A guess the api dropped because it left almost nothing shows struck through. Completions fill the box. */
function Reading({ chips, also = [], emerging = [], suggestions, onDrop, onConfirm, onPick }: { chips: Chip[]; also?: string[]; emerging?: FamilyRead[]; suggestions: string[]; onDrop(k: string): void; onConfirm(k: string): void; onPick(s: string): void }) {
  if (!chips.length && !suggestions.length && !emerging.length) return null;
  return (
    <div className="flex flex-col gap-2" data-testid="reading">
      {chips.length > 0 && <div role="group" aria-label="Read as" className="flex flex-wrap items-center gap-1">
        <span className="t-eyebrow mr-1">Read as</span>
        {chips.map((c) => (
          <span key={c.kind} className={`chip t-tab ${c.applied ? "" : "line-through text-soft"}`}>
            {CHIP_LABEL[c.kind] && <span className="text-soft">{CHIP_LABEL[c.kind]} </span>}{c.value}
            {c.source === "inferred" && c.applied && <button type="button" className="linkbtn ml-1" onClick={() => onConfirm(c.kind)} aria-label={`Keep ${c.value} as a filter`}>guess, keep</button>}
            <button type="button" className="linkbtn ml-1" onClick={() => onDrop(c.kind)} aria-label={`Remove ${c.value}`}>×</button>
          </span>
        ))}
      </div>}
      {/* The titles the role also covers (search v4: synonyms and its family), so the reading is the one the search ran.
          Its own line: inside the 30 px chip it wrapped over the query box (live check, 2026-12-05). */}
      {also.length > 0 && chips.some((c) => c.kind === "role") && <p className="t-meta m-0 text-soft" data-testid="role-also">
        Also covers {also.slice(0, ALSO_SHOWN).join(", ")}{also.length > ALSO_SHOWN ? ` and ${also.length - ALSO_SHOWN} more` : ""}</p>}
      {/* Role families new this week or growing fast, learned from the archive's titles: no list names them. */}
      {emerging.length > 0 && <div role="group" aria-label="New roles" className="flex flex-wrap items-center gap-1" data-testid="emerging">
        <span className="t-eyebrow mr-1">New roles</span>
        {emerging.map((f) => <button key={f.name} type="button" className="chip t-tab" onClick={() => onPick(f.name)}>{f.name} <span className="text-soft">{num(f.jobs)}</span></button>)}
      </div>}
      {suggestions.length > 0 && <ul aria-label="Suggestions" className="m-0 flex list-none flex-wrap gap-1 p-0">
        {suggestions.map((x) => <li key={x}><button type="button" className="chip t-tab" onClick={() => onPick(x)}>{x}</button></li>)}
      </ul>}
    </div>
  );
}
type Matched = { matched?: string[]; other_role?: boolean; level?: string; title_near?: boolean };
const isOther = (h: SearchHit) => !!(h as Matched).other_role;
/** The chips with the level the query named lit: the api allowed it for this search. An empty list allows every type. */
/** The row a new answer selects: the current one while the answer still lists it among the role's jobs, else the first
 *  of them. An other-role job sits in a shut fold, so keeping it left the Result panel on a row the list did not show
 *  (live check, 2026-12-05); only when the answer has nothing else is one picked. */
export function shownSel(data: { results: SearchHit[]; older?: SearchHit[] }, s: string | null): string | null {
  const rows = [...data.results, ...(data.older ?? [])];
  const shown = rows.filter((h) => !isOther(h));
  if (s && shown.some((h) => h.event_id === s)) return s;
  return shown[0]?.event_id ?? rows[0]?.event_id ?? null;
}

export function litRoles(v: RoleType[], data?: QueryRead | null): RoleType[] {
  const t = data?.read?.role_type;
  return t && v.length > 0 && !v.includes(t) ? [...v, t] : v;
}

/**
 * Search: the Steer workbench pointed at jobs. A query and the dials score every recent posting exactly,
 * including the ones that never reached you, with the bar gap or the rule that removed them.
 */
/** How long typing pauses before the results follow it: under a keystroke gap is wasted requests, over feels laggy. */
export const TYPE_PAUSE_MS = 150;

/** What the api read the query as: the corrected words, and the company and place it filtered to. */
function ReadLine({ read }: { read: SearchRead & { note?: string } }) {
  const place = [read.city && read.city.replace(/\b\w/g, (c) => c.toUpperCase()), read.country, read.remote && "remote"].filter(Boolean).join(", ");
  if (!read.shown && !read.company && !place && !read.note) return null;
  return (
    <p className="t-meta m-0" data-testid="searching-for">
      {read.note && <>{read.note}{read.shown || read.company || place ? " · " : ""}</>}
      {read.shown && <>Searching for: <strong className="text-ink-strong">{read.shown}</strong></>}
      {read.company && <>{read.shown ? " · " : ""}at <strong className="text-ink-strong">{read.company}</strong></>}
      {place && <>{read.shown || read.company ? " · " : ""}in <strong className="text-ink-strong">{place}</strong></>}
    </p>
  );
}

/** The query box keeps the typed text itself: a keystroke renders this box only, not the page and its results table
 * (10-14 ms a key at 6x CPU, three keys in one frame made a 228 ms frame). The page hears the text once typing
 * pauses (onSettle, TYPE_PAUSE_MS) or on Enter; `value` from the page (start-up query) replaces the box's text. */
const QueryBox = memo(function QueryBox({ value, onType, onSettle, onEnter }: { value: string; onType: (v: string) => void; onSettle: (v: string) => void; onEnter: (v: string) => void }) {
  const [v, setV] = useState(value);
  const told = useRef(value); // the text the page last heard
  useEffect(() => { if (value !== told.current) { told.current = value; setV(value); } }, [value]);
  useEffect(() => {
    const t = window.setTimeout(() => { if (v !== told.current) { told.current = v; onSettle(v); } }, TYPE_PAUSE_MS);
    return () => window.clearTimeout(t);
  }, [v, onSettle]);
  return <textarea id="job-q" rows={3} value={v} onChange={(e) => { setV(e.target.value); onType(e.target.value); }} className="field t-body resize-none"
    onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); told.current = v; onEnter(v); } }} />;
});

export function SearchView() {
  const { api, profile, sample } = useJobs();
  const cue = useClickCue();
  const p = profile.state === "ready" ? profile.data : null;
  // text: what the page last heard from the box (a pause or Enter); textRef: the box's latest keystroke, for Search.
  const [text, setText] = useState("");
  const textRef = useRef("");
  const [days, setDays] = useState<(typeof DAYS)[number]>("30");
  const [showAll, setShowAll] = useState(false);
  // "Pay too low" on a skipped job leaves a one-time hint here: start sorted by pay.
  const startSort = (() => { try { const v = localStorage.getItem("wl.jobs.sort"); if (v) localStorage.removeItem("wl.jobs.sort"); return v === "pay" ? "pay" as const : "score" as const; } catch { return "score" as const; } })();
  const [sortBy, setSortBy] = useState<SortBy>(startSort);
  const sortRef = useRef<SortBy>(startSort);
  // Estimated pay sorts beside stated pay only when asked; it stays labelled "est." either way.
  const [withEst, setWithEst] = useState(false);
  const estRef = useRef(false);
  const stageRef = useRef<HTMLElement>(null); // on a phone, Search brings the results into view (e2e-live #15)
  // null: the owner has not touched the fold; it then opens by itself when the window holds few of the role's jobs.
  const [oldFold, setOldFold] = useState<boolean | null>(null);
  const [otherFold, setOtherFold] = useState(false);
  const hb = useHideBlocked();
  // Role types for this search only; null follows the profile's list (JR-51).
  const [roles, setRoles] = useState<RoleType[] | null>(null);
  const rolesRef = useRef(roles);
  rolesRef.current = roles;
  // The box's reading as typed (GET /search/read), and the chip kinds the owner removed or confirmed.
  const [reading, setReading] = useState<SearchReadAnswer | null>(null);
  const [chipEdits, setChipEdits] = useState<{ drop: string[]; confirm: string[] }>({ drop: [], confirm: [] });
  const chipRef = useRef(chipEdits);
  chipRef.current = chipEdits;
  const readTimer = useRef(0);
  const [w, setW] = useState<Weights>({});
  const wRef = useRef(w);
  wRef.current = w;
  // typed: the answer came from a search fired by typing (its list replaces the last one without sliding rows).
  const [res, setRes] = useState<{ state: "idle" | "loading" | "ready" | "error"; data?: SearchResult; message?: string; asked?: string; refreshing?: boolean; typed?: boolean }>({ state: "idle" });
  // Jobs the background refresh found since the last answer: ids to mark, and when that answer was made.
  const [fresh, setFresh] = useState<{ ids: Set<string>; since: number } | null>(null);
  const [sel, setSel] = useState<string | null>(null);
  const [liveW, setLiveW] = useState<Weights | null>(null);
  const ticked = useRef(0);
  const [tab, setTab] = useState<StageTab>("results");
  const [opened, setOpened] = useState<Set<StageTab>>(new Set(["results"]));
  const pick = (t: StageTab) => { setTab(t); setOpened((o) => (o.has(t) ? o : new Set(o).add(t))); };
  const [activity, reloadActivity] = useLoad<Activity>((a) => a.activity(), api);
  const seq = useRef(0);
  const [watching, setWatching] = useState<{ state: "idle" | "busy" | "done" | "error"; text?: string; msg?: string }>({ state: "idle" });
  // The search and its dials become a Subscription (POST /subscriptions) with its own calibrated bar.
  const watchSearch = async () => {
    setWatching({ state: "busy" });
    // No threshold: sending one would make the watch's bar manual; the api calibrates it (its top 20 a month).
    const q = textRef.current.trim();
    try { await api.watchSearch({ text: q, weights: wRef.current }); setWatching({ state: "done", text: q }); }
    catch (e) { setWatching({ state: "error", msg: e instanceof Error ? e.message : "Not saved." }); }
  };

  // quiet: a search fired by typing. The last results stay on screen until the new ones land (no loader, no sound), so
  // the list re-ranks under the owner's typing instead of blinking.
  const run = async (q = textRef.current, d = days, weights = wRef.current, everything = showAll, quiet = false) => {
    const n = ++seq.current;
    const body = { text: q, weights, days: Number(d), all: everything, ...(sortRef.current === "pay" ? { sort: "pay" as const, ...(estRef.current ? { include_estimates: true } : {}) } : {}), ...(rolesRef.current ? { role_types: rolesRef.current } : {}),
      ...(chipRef.current.drop.length ? { drop: chipRef.current.drop } : {}), ...(chipRef.current.confirm.length ? { confirm: chipRef.current.confirm } : {}) };
    const key = searchKey(body) + JSON.stringify([chipRef.current.drop, chipRef.current.confirm]);
    // Stale-while-revalidate: the last answer to this question shows at once; only a cold search shows the loader.
    const hit = getCached(key);
    setFresh(null);
    if (hit) { setLiveW(null); setRes({ state: "ready", data: hit.data, asked: q, refreshing: true, typed: quiet }); setSel((s) => shownSel(hit.data, s)); }
    else if (quiet) setRes((r) => (r.data ? { ...r, refreshing: true } : { ...r, state: "loading", refreshing: false }));
    else setRes((r) => ({ ...r, state: "loading", refreshing: false }));
    try {
      const data = await api.search(body);
      // Only the newest request may land; an older, slower one must not overwrite it.
      if (n === seq.current) {
        putCached(key, data);
        const added = hit ? newSince(hit.data, data) : [];
        if (added.length) { sounds.jobArrived(added[0].score, innerWidth / 2); setFresh({ ids: new Set(added.map((h) => h.event_id)), since: hit!.at }); }
        else if (!hit && !quiet) sounds.ladderReady(innerWidth / 2);
        const land = () => {
          setLiveW(null); setRes({ state: "ready", data, asked: q, typed: quiet });
          setSel((s) => shownSel(data, s));
        };
        // A typed answer renders as a transition: React renders it in slices between keystrokes and frames, where one
        // render plus its layout was a 33 ms frame at 6x CPU (lag trace, 2026-12-03).
        if (quiet) startTransition(land); else land();
      }
    } catch (e) {
      if (n === seq.current) setRes(hit ? { state: "ready", data: hit.data, asked: q } : { state: "error", message: e instanceof Error ? e.message : "Search failed." });
    }
  };
  // Start from the most wanted interest, so the page has something to show (an older profile's target role, kept
  // readable, when there is none). With neither there is nothing to ask yet: the api refuses an empty query, and an
  // error before the first keystroke reads as a fault.
  useEffect(() => {
    if (!p || res.state !== "idle") return;
    const first = aimOf(p)[0]?.label ?? p.target_role.trim();
    setText(first); textRef.current = first; setW(p.weights); wRef.current = p.weights;
    if (first) void run(first, days, p.weights);
  }, [p]); // eslint-disable-line react-hooks/exhaustive-deps

  // Live search: the results follow the typing, one request per pause, newest answer wins (seq). The box's callbacks
  // are stable (it is memoised) and reach the current run through a ref.
  const latest = useRef<{ run: typeof run; setText: typeof setText; readBox(v: string): void }>({ run, setText, readBox: () => {} });
  const readBox = (v: string) => {
    window.clearTimeout(readTimer.current);
    if (v.trim().length < 2) { setReading(null); return; }
    readTimer.current = window.setTimeout(() => {
      api.searchRead(v).then((a) => { if (textRef.current === v) setReading(a); }, () => {});
    }, READ_PAUSE_MS);
  };
  latest.current = { run, setText, readBox };
  const onType = useCallback((v: string) => { textRef.current = v; latest.current.readBox(v); }, []);
  const onSettle = useCallback((v: string) => { latest.current.setText(v); if (v.trim().length >= 2) void latest.current.run(v, undefined, undefined, undefined, true); }, []);
  const onEnter = useCallback((v: string) => { textRef.current = v; latest.current.setText(v); void latest.current.run(v); }, []);

  if (profile.state === "error") return <ProfileError load={profile} />;
  const [asking, setAsking] = useState<MarketSkill | null>(null);
  // A market skill narrows the results to the postings asking for it.
  // JR-49: while a dial is dragged the results re-rank here from the api's dot products; release asks the api again.
  const basis = basisOf(res.data?.spoke_ids, res.data?.dots, res.data?.results ?? []);
  const all = useMemo(() => (liveW && basis && res.data ? rerankHits(res.data.results, basis, liveW) : res.data?.results ?? []), [res.data, liveW, basis]);
  const only = (xs: SearchHit[]) => sortHits(asking ? xs.filter((h) => asking.event_ids.includes(h.event_id)) : xs, sortBy);
  const hits0 = only(all), older0 = only(res.data?.older ?? []);
  const hits = hits0.filter((h) => !hb.isBlocked(h)), older = older0.filter((h) => !hb.isBlocked(h));
  const cant = [...hits0, ...older0].filter((h) => hb.isBlocked(h));
  const current = hits.find((h) => h.event_id === sel) ?? older.find((h) => h.event_id === sel) ?? null;
  const orderKey = hits.map((h) => h.event_id).join(",");
  useEffect(() => {
    if (!liveW || performance.now() - ticked.current < 120) return;
    ticked.current = performance.now();
    sounds.step(Math.min(4, 1 + (orderKey.length % 4)), 4, innerWidth / 4);
  }, [orderKey]); // eslint-disable-line react-hooks/exhaustive-deps
  // Jobs of the role the query names lead; other roles fold below them (search v3).
  const roleHits = hits.filter((h) => !isOther(h)), roleOlder = older.filter((h) => !isOther(h));
  const otherHits = [...hits, ...older].filter(isOther);
  // A window with fewer than 3 jobs of the role, and more still open from before it: those are the answer, not a fold
  // to hunt for (search-health-1206: 6 of 12 graduate queries, 13 older "software engineer London").
  const olderOpen = oldFold ?? (roleHits.length < 3 && roleOlder.length > 0);
  // The api sends the best 200 other-role jobs per list and counts them all (unrelated).
  const otherTotal = Math.max(otherHits.length, (res.data as QueryRead | undefined)?.unrelated ?? 0);
  const chipsNow: Chip[] = (res.data as QueryRead | undefined)?.read?.chips ?? reading?.read.chips ?? [];
  const roleChip = chipsNow.find((c) => c.kind === "role");
  const editChips = (e: { drop: string[]; confirm: string[] }) => { setChipEdits(e); chipRef.current = e; void run(); };
  // "show" on the other roles: open their fold, or, when the owner kept the role as a filter, let them back in.
  const showOthers = () => {
    if (roleChip?.source === "confirmed") { editChips({ drop: chipEdits.drop, confirm: chipEdits.confirm.filter((k) => k !== "role") }); setOtherFold(true); return; }
    setOtherFold(true);
    requestAnimationFrame(() => document.getElementById("search-other-btn")?.scrollIntoView?.({ block: "start", behavior: "smooth" }));
  };

  return (
    <div className="bench search" {...cue}>
      <Panel area="a-list" title="Search jobs" titleId="search-title">
        <SampleLine />
        <div className="scroll flex flex-1 flex-col">
          <form className="flex flex-col gap-3 p-4" role="search" aria-label="Search jobs" onSubmit={(e) => { e.preventDefault(); void run(); if (innerWidth < 900) requestAnimationFrame(() => stageRef.current?.scrollIntoView({ block: "start", behavior: "smooth" })); }}>
            <label htmlFor="job-q" className="t-label">What are you looking for?</label>
            <QueryBox value={text} onType={onType} onSettle={onSettle} onEnter={onEnter} />
            {/* The search's own chips (with what it applied) once it lands; the box's reading before then. */}
            <Reading chips={chipsNow} also={roleAlso((res.data as QueryRead | undefined)?.read ?? (reading?.read as QueryRead["read"] | undefined), chipsNow.find((c) => c.kind === "role")?.value)}
              emerging={(reading?.read as QueryRead["read"] | undefined)?.emerging ?? (res.data as QueryRead | undefined)?.read?.emerging ?? []} suggestions={reading?.suggestions ?? []}
              onDrop={(k) => editChips({ drop: [...chipEdits.drop.filter((x) => x !== k), k], confirm: chipEdits.confirm.filter((x) => x !== k) })}
              onConfirm={(k) => editChips({ drop: chipEdits.drop.filter((x) => x !== k), confirm: [...chipEdits.confirm.filter((x) => x !== k), k] })}
              onPick={(x) => { textRef.current = x; setText(x); setReading(null); void run(x); }} />
            <Segment label="Posted within" value={days} onChange={(v) => { setDays(v as typeof days); void run(textRef.current, v as typeof days); }}
              items={DAYS.map((d) => ({ value: d, label: `${d} days` }))} />
            <RoleChips label="Role types" value={litRoles(roles ?? p?.rules?.role_types ?? [], res.data as QueryRead | undefined)}
              onChange={(v) => { setRoles(v); rolesRef.current = v; void run(); }} />
            {roles && <p className="t-meta m-0">This search only. <button type="button" className="linkbtn" onClick={() => { setRoles(null); rolesRef.current = null; void run(); }}>Use my profile's role types</button></p>}
            <Segment label="Which postings" value={showAll ? "all" : "rules"} onChange={(v) => { setShowAll(v === "all"); void run(textRef.current, days, wRef.current, v === "all"); }}
              items={[{ value: "rules", label: "Your rules" }, { value: "all", label: "Everything" }]} />
            <HideBlockedToggle on={hb.hide} onChange={hb.set} />
            <div className="flex flex-wrap items-center gap-2">
              <button type="submit" className="btn primary t-tab" disabled={res.state === "loading"}><SearchIcon />Search</button>
              <button type="button" className="btn ghost t-tab" onClick={() => void watchSearch()} disabled={watching.state === "busy" || !text.trim()}><Eye />Watch this</button>
            </div>
            <p className="t-meta m-0" role="status" aria-label="Watch status">
              {watching.state === "done" ? `Watching "${watching.text}": new jobs that match it reach your inbox.` : watching.state === "error" ? <span className="text-fault">{watching.msg}</span> : null}
            </p>
          </form>
          <Sweep activity={activity} reload={reloadActivity} />
        </div>
      </Panel>

      <section ref={stageRef} aria-label="Search stage" className="panel a-stage relative overflow-hidden">
        <div className="relative flex min-h-0 flex-1 flex-col bg-stage">
          <IsoGrid />
          <div className="relative z-[1] flex flex-wrap items-center gap-3 p-3">
            <Tabs<StageTab> idPrefix="search" label="Search view" value={tab} onChange={pick}
              tabs={[{ id: "results", label: "Results" }, { id: "dials", label: "Dials" }, { id: "more", label: "More" }]} />
            {tab === "results" && <p className="t-meta m-0" aria-live="polite">
              {/* Plain words, each count a way to see what it counts (search v3). */}
              {res.state === "loading" ? "Searching." : res.data ? <Summary matches={roleHits.length + roleOlder.length} days={res.data.days} all={res.data.all} asking={asking?.skill}
                hidden={(res.data as QueryRead).hidden_role ?? res.data.hidden} other={(res.data as QueryRead).unrelated ?? 0} cached={res.data.cached} took={res.data.took_ms}
                onHidden={() => { setShowAll(true); void run(textRef.current, days, wRef.current, true); }} onOther={showOthers} /> : "Type, then Search."}
            </p>}
            {tab === "results" && res.data?.read && <ReadLine read={res.data.read} />}
            {tab === "results" && res.asked && (
              <CoverageLine q={res.asked} typed={!!res.typed} everything={showAll}
                onEverything={() => { setShowAll(true); void run(res.asked, days, wRef.current, true); }}
                onLanded={() => void run(res.asked, days, wRef.current, showAll)} />
            )}
            {tab === "results" && <Segment label="Sort" value={sortBy} onChange={(v) => { const was = sortRef.current; setSortBy(v as SortBy); sortRef.current = v as SortBy; if (v === "pay" || was === "pay") void run(); }} items={[{ value: "score", label: "Best match" }, { value: "newest", label: "Newest" }, { value: "pay", label: "Pay" }]} />}
            {tab === "results" && sortBy === "pay" && <label className="flex items-center gap-2 t-body"><input type="checkbox" checked={withEst} onChange={(e) => { setWithEst(e.target.checked); estRef.current = e.target.checked; void run(); }} />Include estimates</label>}
            {asking && <button type="button" className="chip t-tab" onClick={() => setAsking(null)} aria-label={`Show all results, not only ${asking.skill}`}>{asking.skill} ×</button>}
          </div>
          {/* Every tab's panel stays mounted once opened and is only hidden, so switching tabs costs no fetch and no remount. */}
          {/* contain: a new list lays out and paints inside this panel only, not the page around it. */}
          <div {...tabPanelProps("search", "results")} hidden={tab !== "results"} tabIndex={0} className="scroll relative z-[1] min-h-0 flex-1 px-4 pb-4" style={{ contain: "layout paint" }}>
            {res.state === "error" ? <SearchError message={res.message} onRetry={() => void run()} />
              : <>
                {fresh && <p role="status" className="swap-in t-body m-0 mb-2 border bg-panel px-3 py-2" style={{ borderColor: "var(--match)" }} data-testid="new-since">
                  <span className="pill match t-eyebrow mr-2">New</span>{fresh.ids.size} new since {clock(fresh.since)}, marked below.
                </p>}
                {res.state === "loading" && !res.refreshing && <SearchProgress days={Number(days)} asked={text.trim()} />}
                {res.state === "loading" && !res.data && <SkeletonRows />}
                {!(res.state === "loading" && !res.data) &&
                <Results hits={roleHits} fresh={fresh?.ids} sel={sel} onSelect={setSel} by={sortBy} still={res.typed && !liveW} empty={res.state === "idle" ? "Nothing searched yet. Type a role or skill on the left and press Search, or set your target role on Profile and it fills in here."
                  : otherHits.length && roleChip ? roleOlder.length ? `No ${roleChip.value} roles posted in this window. ${roleOlder.length} older ${roleOlder.length === 1 ? "one is" : "ones are"} still open, below.`
                    : `No ${roleChip.value} roles fit in this window. Other roles are below.` : undefined} />}
                <HiddenBy by={res.data?.hidden_by} />
                <CantApply items={cant} onShow={hb.show} />
                {roleOlder.length > 0 && (
                  <>
                    <button type="button" className="group-row-btn t-tab mt-3" aria-expanded={olderOpen} aria-controls="search-older" onClick={() => setOldFold(!olderOpen)}>
                      <span aria-hidden="true" className={`inline-block transition-transform ${olderOpen ? "rotate-90" : ""}`}>›</span> Older, still open ({roleOlder.length})
                    </button>
                    {olderOpen && <div id="search-older"><Results hits={roleOlder} sel={sel} onSelect={setSel} by={sortBy} older /></div>}
                  </>
                )}
                {otherHits.length > 0 && (
                  <>
                    <button id="search-other-btn" type="button" className="group-row-btn t-tab mt-3" aria-expanded={otherFold} aria-controls="search-other" onClick={() => setOtherFold(!otherFold)}>
                      <span aria-hidden="true" className={`inline-block transition-transform ${otherFold ? "rotate-90" : ""}`}>›</span> Other roles ({otherHits.length < otherTotal ? `best ${num(otherHits.length)} of ${num(otherTotal)}` : num(otherHits.length)}){roleChip ? `: title has no "${roleChip.value}"` : ""}
                    </button>
                    {otherFold && <div id="search-other"><Results hits={otherHits} sel={sel} onSelect={setSel} by={sortBy} label="Other roles" /></div>}
                  </>
                )}
              </>}
          </div>
          <div {...tabPanelProps("search", "dials")} hidden={tab !== "dials"} tabIndex={0} className="scroll relative z-[1] min-h-0 flex-1 px-4 pb-4">
            <div className="mx-auto max-w-[560px]">
              <FitRadar concepts={dialConcepts(p?.own_spokes)} weights={w} onChange={(x) => { setW(x); setLiveW(x); }} onDragEnd={() => void run(textRef.current, days, wRef.current)} />
              <p className="t-meta text-center">Dials here only change this search. Your inbox keeps its own.</p>
            </div>
          </div>
          {opened.has("more") && (
            <div {...tabPanelProps("search", "more")} hidden={tab !== "more"} tabIndex={0} className="scroll relative z-[1] flex min-h-0 flex-1 flex-col gap-6 px-4 pb-4">
              <section aria-labelledby="whatif-h" className="mx-auto w-full max-w-[820px]">
                <h2 id="whatif-h" className="t-label m-0 mb-2">Try a skill of your own</h2>
                <WhatIfPanel load={(skills) => api.whatIf(skills)} />
              </section>
              <section aria-label="Versus LinkedIn and Trackr" className="mx-auto w-full max-w-[820px]">
                <BaselinesTab />
              </section>
            </div>
          )}
        </div>
      </section>

      <SearchDetails hit={current} />
      <MarketDock onSkill={(m) => { setAsking(m); setTab("results"); }} sample={sample} />
    </div>
  );
}

/** What happened to a job, in plain words on the 0 to 100 scale's terms (lib/fit.ts). */
export function outcomeText(h: Judged): string {
  if (h.outcome === "delivered") return "Reached you";
  if (h.outcome === "closed") return "Closed";
  if (h.outcome === "removed") return `Removed: ${h.rule ?? "rule"}`;
  return fitWords(h.score, h.bar);
}

/** The main reason a row sits where it does: the query's words in its title, or only its meaning. */
function rankReason(h: SearchHit): string {
  const m = (h as Matched).matched;
  if (isOther(h)) return "Other role: close in meaning only";
  // The role by its title's meaning, with no word of it (search v4: title vectors).
  if ((h as Matched).title_near) return "Title means the role";
  if (m?.length) return `Title has ${m.join(", ")}`;
  return "Close in meaning";
}

/** The answer in plain words: jobs of the role, then what the rules hid and what was another role, each count a
 *  button that shows what it counts. */
function Summary({ matches, days, all, asking, hidden, other, cached, took, onHidden, onOther }: { matches: number; days: number; all?: boolean; asking?: string; hidden?: number; other: number; cached?: boolean; took?: number; onHidden(): void; onOther(): void }) {
  return (
    <>
      <span className="t-num text-ink-strong">{num(matches)}</span> {matches === 1 ? "match" : "matches"} · {days} days{all ? " · no rules" : ""}{asking ? ` · ${asking}` : ""}
      {!!hidden && <> · {num(hidden)} matching {hidden === 1 ? "job" : "jobs"} hidden by your rules (<button type="button" className="linkbtn" onClick={onHidden} aria-label={`Show the ${num(hidden)} jobs your rules hid`}>show them</button>)</>}
      {other > 0 && <> · {num(other)} other {other === 1 ? "role" : "roles"} (<button type="button" className="linkbtn" onClick={onOther} aria-label={`Show the ${num(other)} other roles`}>show</button>)</>}
      {cached ? <span className="t-meta text-soft"> · cached</span> : took ? <span className="t-meta text-soft"> · {(took / 1000).toFixed(1)} s</span> : null}
    </>
  );
}
const outcomePill = (h: Judged) => (h.outcome === "above_bar" || h.outcome === "delivered" ? "match" : h.outcome === "removed" ? "fault" : "below");

function Results({ hits, sel, onSelect, by, older, label, fresh, still, empty = "No postings fit that search in this window. Try a wider window under Posted within, or switch Which postings to Everything to see what your rules removed." }: { hits: SearchHit[]; sel: string | null; onSelect(id: string): void; by: SortBy; older?: boolean; label?: string; empty?: string; fresh?: Set<string>; still?: boolean }) {
  const ref = useRef<HTMLTableElement>(null);
  useFlip(ref, hits.map((h) => h.event_id).join(","), 260, still);
  if (hits.length === 0) return <p className="t-body m-0 max-w-[52ch]">{empty}</p>;
  return (
    <table ref={ref} className="dtable results-table bg-panel">
      <caption className="sr-only">{label ?? (older ? "Older postings, still open" : "Search results")}, {by === "score" ? "best match first" : by === "pay" ? "highest pay first" : "newest first"}</caption>
      <thead><tr><th scope="col" className="r">Match</th><th scope="col" className="w-[48%]">Job</th><th scope="col">What happened</th></tr></thead>
      <tbody>
        {hits.map((h) => (
          <tr key={h.event_id} data-flip={h.event_id} data-selected={h.event_id === sel} data-new={fresh?.has(h.event_id) || undefined}>
            <td className="r t-data align-top pt-[10px]" title={`Score ${h.score.toFixed(2)}, bar ${h.bar.toFixed(2)}`}>{fitScore(h.score, h.bar)}</td>
            <td className="t-body max-w-[560px] whitespace-normal py-2">
              <span className="flex items-start gap-2">
                <CompanyMark name={h.company.name} logo={h.company.logo} />
                {/* Two lines a row: what and where, then the badges with pay at the end (owner: rows were four lines). */}
                <span className="result-main">
                  <span className="result-line">
                    <button type="button" className="linkbtn min-w-0 truncate text-left" title={h.title} aria-pressed={h.event_id === sel} onClick={() => onSelect(h.event_id)}>
                      <span className="font-semibold text-ink-strong">{h.title}</span>
                    </button>
                    <span className="t-meta flex-none">{h.company.name} · {age(h.published_at)}</span>
                  </span>
                  <span className="result-tags">
                    <MatchBadge score={h.score} bar={h.bar} />
                    {/* Why a lower score can sit higher: Best match follows the query's words in the title first. */}
                    <RoleBadge title={h.title} />
                    <CompanyChip id={h.company.id} />
                    <SourceMark source={h.source} />
                    <BandBadge e={h.eligibility} />
                    <VerdictNotes verdict={h.verdict} pay={h.pay} clip />
                  </span>
                </span>
              </span>
            </td>
            {/* Plain words and the main reason it ranked here (search v3: "−0.00 under bar" and a bar said nothing). */}
            <td className="align-top py-2">
              <span className="flex flex-col items-start gap-1">
                <span className={`pill t-label shrink-0 ${outcomePill(h)}`}>{outcomeText(h)}</span>
                <span className="t-meta" data-testid="matched">{rankReason(h)}</span>
                {(h as Matched).level && <span className="t-meta text-soft" data-testid="level-guess">{(h as Matched).level}</span>}
              </span>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function SearchDetails({ hit }: { hit: SearchHit | null }) {
  const { api, sample } = useJobs();
  const [watch, setWatch] = useState<{ id?: string; state: "idle" | "busy" | "done" | "error"; msg?: string }>({ state: "idle" });
  useEffect(() => setWatch({ state: "idle" }), [hit?.event_id]);
  // Companies whose watched_by holds me, read once; a successful Watch adds to it.
  const [watched, setWatched] = useState<Set<string>>(new Set());
  useEffect(() => { let off = false; api.watchedCompanies().then((ids) => { if (!off) setWatched(new Set(ids)); }, () => {}); return () => { off = true; }; }, [api]);
  const co = hit?.company;
  // A pasted job's company is just a name, with no board to poll: the api has no company to watch.
  const canWatch = !!co?.id && !hit?.event_id.startsWith("paste:");
  const doWatch = async () => {
    if (!co || !canWatch) return;
    setWatch({ state: "busy" });
    try { await api.watchCompany(co.id); setWatch({ id: co.id, state: "done" }); setWatched((w) => new Set(w).add(co.id)); }
    catch (e) { setWatch({ id: co.id, state: "error", msg: `Couldn't watch ${co.name}: ${e instanceof Error && e.message ? e.message : "not saved"}.` }); }
  };
  return (
    <Panel area="a-details" title="Result" titleId="result-title">
      <div className="scroll flex flex-1 flex-col gap-3 p-4">
        {!hit ? <p className="t-meta m-0">Pick a result to see its score.</p> : (
          <div key={hit.event_id} className="swap-in flex flex-col gap-3">
            <h3 className="t-body m-0 font-semibold text-ink-strong">{hit.title}<span className="t-meta font-normal"> · {co?.name}</span></h3>
            <p className="t-data m-0 text-ink-strong" aria-label={`Match ${fitScore(hit.score, hit.bar)} of 100, needs ${FIT_BAR} (score ${hit.score.toFixed(2)}, bar ${hit.bar.toFixed(2)})`}>
              <Figure value={fitScore(hit.score, hit.bar)} decimals={0} className="text-[22px]" />
              <span className="t-meta"> of 100 · needs {FIT_BAR} · {rankReason(hit)}</span>
            </p>
            <span className="relative block h-[6px] bg-tint" aria-hidden="true">
              <span className="block h-full" style={{ width: `${fitScore(hit.score, hit.bar)}%`, background: hit.gap >= 0 ? "var(--match)" : "var(--ink-faint)" }} />
              <span className="absolute -top-1 block h-[14px] w-[2px] bg-ink-strong" style={{ left: `${FIT_BAR}%` }} />
            </span>
            {hit.skills && hit.skills.length > 0 && (
              <ul className="m-0 flex list-none flex-wrap gap-1 p-0" aria-label="Skills asked">
                {hit.skills.map((k) => <li key={k} className="pill below t-data">{k}</li>)}
              </ul>
            )}
            <div className="border-t pt-3" style={{ borderColor: "var(--line-soft)" }}>
              <span className={`pill t-label ${outcomePill(hit)}`}>{outcomeText(hit)}</span>
              {hit.outcome === "removed" && <p className="t-meta m-0 mt-2">Removed before scoring</p>}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {canWatch && co && (watched.has(co.id)
                ? <span className="pill match t-label"><Eye size={12} />Watching {co.name}</span>
                : <button type="button" className="btn primary t-tab" onClick={() => void doWatch()} disabled={watch.state === "busy"}><Eye />Watch {co.name}</button>)}
              <a className="btn ghost t-tab no-underline" href={hit.url} target="_blank" rel="noreferrer">Posting <External /></a>
            </div>
            <p className="t-meta m-0" role="status">
              {watch.state === "done" ? `Watching ${co?.name}: its job board is now checked on every sweep.` : null}
            </p>
            {watch.state === "error" && <p role="alert" className="t-meta m-0 text-fault">{watch.msg}</p>}
            {sample && <SampleNote>Sample scores</SampleNote>}
          </div>
        )}
      </div>
    </Panel>
  );
}

/** Ingest's sweep: when each source was last checked, what it found, and a countdown to the next check. */
export function Sweep({ activity, reload }: { activity: ReturnType<typeof useLoad<Activity>>[0]; reload(): void }) {
  const { api, sample } = useJobs();
  const [now, setNow] = useState(Date.now());
  const [check, setCheck] = useState<{ state: "idle" | "busy" | "done" | "error"; msg?: string; until?: number }>({ state: "idle" });
  useEffect(() => { const t = window.setInterval(() => setNow(Date.now()), 1000); return () => window.clearInterval(t); }, []);
  const sources = activity.state === "ready" ? activity.data.sources : [];
  const next = sources.map((s) => (s.next_due ? Date.parse(s.next_due) : Infinity)).reduce((a, b) => Math.min(a, b), Infinity);
  const cooling = check.until !== undefined && check.until > now;
  const doCheck = async () => {
    setCheck({ state: "busy" });
    // The api allows one check per 5 minutes; the button counts that down rather than asking again.
    try { await api.checkNow(); setCheck({ state: "done", until: Date.now() + 5 * 60e3 }); reload(); }
    catch (e) { setCheck({ state: "error", msg: e instanceof Error ? e.message : "Check failed." }); }
  };
  return (
    <section aria-labelledby="sweep-title" className="border-t" style={{ borderColor: "var(--line-soft)" }}>
      <div className="flex items-center gap-2 px-4 pb-1 pt-3">
        <h3 id="sweep-title" className="t-eyebrow m-0 text-ink-strong">Sweep</h3>
        {Number.isFinite(next) && <span className="t-meta" aria-label="Next check">{next - now <= 0 ? "next check due" : <>next in <span className="t-num">{countdown(next - now)}</span></>}</span>}
        {!sample && (
          <button type="button" className="btn ghost t-tab ml-auto" onClick={() => void doCheck()} disabled={check.state === "busy" || cooling}>
            {check.state === "busy" ? "Checking…" : "Check now"}
          </button>
        )}
      </div>
      <p className="t-meta m-0 px-4" role="status">
        {check.state === "done" ? (cooling ? `Checked. Again in ${countdown(check.until! - now)}.` : "Checked.") : check.state === "error" ? <span className="text-fault">{check.msg}</span> : null}
      </p>
      {sources.length > 0 && (
        <dl className="m-0 grid grid-cols-3 gap-2 px-4 pb-3 pt-1" aria-label="Last sweep">
          {[
            ["Sources", String(sources.length)],
            ["New found", num(sources.reduce((n, s) => n + (s.outcome === "published" ? s.published : 0), 0))],
            ["Last check", sources.some((s) => s.last_check) ? age(sources.map((s) => s.last_check).filter(Boolean).sort().at(-1)!, now) : "never"],
          ].map(([k, v]) => (
            <div key={k} className="flex flex-col"><dt className="t-label">{k}</dt><dd className="t-num m-0 text-ink-strong">{v}</dd></div>
          ))}
        </dl>
      )}
      {sources.length > 0 && (
        <dl className="m-0 grid grid-cols-3 gap-2 px-4 pb-3" aria-label="Today's sweep">
          {[
            ["New today", num(sources.reduce((n, s) => n + (s.day === todayUtc(now) ? s.day_opened ?? 0 : 0), 0))],
            ["Closed today", num(sources.reduce((n, s) => n + (s.day === todayUtc(now) ? s.day_closed ?? 0 : 0), 0))],
            ["Open breakers", num(sources.filter((s) => breakerState(s, now) !== "").length)],
          ].map(([k, v]) => (
            <div key={k} className="flex flex-col"><dt className="t-label">{k}</dt><dd className="t-num m-0 text-ink-strong">{v}</dd></div>
          ))}
        </dl>
      )}
      {activity.state === "error" && <p className="t-meta m-0 px-4 text-fault">Sweep status unavailable: {activity.message}</p>}
      <table className="dtable">
        <caption className="sr-only">Job sources</caption>
        <thead><tr><th scope="col">Source</th><th scope="col">Checked</th><th scope="col" className="r">Found</th></tr></thead>
        <tbody>
          {sources.map((s) => (
            <tr key={s.id}>
              <td className="t-meta max-w-[140px] truncate text-ink" title={s.id}>{sourceName(s.id)}</td>
              <td className="t-meta">{s.last_check ? age(s.last_check, now) : "never"}</td>
              <td className="r t-data">{breakerState(s, now) ? <span className="text-fault" title={s.error}>{breakerState(s, now) === "open" ? "breaker open" : "breaker half open"}</span> : s.outcome === "error" ? <span className="text-fault" title={s.error}>error</span> : s.outcome === "held" ? <span className="text-fault" title={s.error}>held</span> : s.outcome === "published" ? <span className="text-match-text">{num(s.published)} new</span> : <span className="text-soft">same</span>}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

/** Ingest stores only "open"; once breaker_until has passed a trial poll is allowed, which the api reports as half_open. */
const breakerState = (s: SourceSweep, now: number): "" | "open" | "half_open" =>
  s.breaker !== "open" ? "" : s.breaker_until && Date.parse(s.breaker_until) <= now ? "half_open" : "open";
/** The UTC date ingest stamps on its per-day counts, so yesterday's counts are not shown as today's. */
const todayUtc = (now: number) => new Date(now).toISOString().slice(0, 10);

const ATS: Record<string, string> = { greenhouse: "Greenhouse", lever: "Lever", ashby: "Ashby", workable: "Workable", hn: "HN" };
/** "greenhouse:ferrous-labs" reads as "Greenhouse · ferrous-labs". */
const sourceName = (id: string) => { const [a, ...b] = id.split(":"); return b.length ? `${ATS[a] ?? a} · ${b.join(":")}` : ATS[a] ?? a; };

const countdown = (ms: number) => {
  const s = Math.max(0, Math.round(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};

/** An idle tab panel: still laid out in its own layer, only hidden (.is-off), so a switch restyles nothing but one
 *  inherited property. content-visibility: hidden restyled the whole revealed subtree (18 to 23 ms at 6x CPU), and
 *  so did toggling inert (930 elements, 27 to 37 ms); visibility takes the fast path for inherited properties and
 *  also keeps the panel out of the tab order and the accessibility tree. aria-hidden says so to tools without CSS. */
const offProps = (off: boolean) => (off ? { "aria-hidden": true } : {});

/** Skills the market asks for: by companies asking, repeats, and whether your CV covers each. */
function MarketDock({ onSkill, sample }: { onSkill(skill: MarketSkill): void; sample: boolean }) {
  const { api, profile, setProfile } = useJobs();
  const [scope, setScope] = useState<MarketScope>("seen");
  const [mtab, setMtab] = useState<"families" | "skills">("families");
  const [skillsOpened, setSkillsOpened] = useState(false);
  // Stable props, so a tab switch re-renders the two panel wrappers and not the skill table (memo SkillsBody).
  const onSkillRef = useRef(onSkill);
  onSkillRef.current = onSkill;
  const pickSkill = useCallback((m: MarketSkill) => onSkillRef.current(m), []);
  const want = useMemo(() => (profile.state === "ready" ? async (skill: string) => {
    const learn = profile.data.learn ?? [];
    await api!.putLearn([...learn.filter((x) => x.toLowerCase() !== skill.toLowerCase()), skill]);
    setProfile(await api!.getProfile());
  } : undefined), [profile, api, setProfile]);
  useEffect(() => { if (mtab === "skills") setSkillsOpened(true); }, [mtab]);
  // The skill table mounts collapsed once the page is idle, so its first open is a toggle: mounting it on the click
  // was two 33 ms frames at 6x CPU.
  useEffect(() => {
    const ric = window.requestIdleCallback ?? ((f: () => void) => window.setTimeout(f, 1500));
    const cic = window.cancelIdleCallback ?? window.clearTimeout;
    const id = ric(() => setSkillsOpened(true), { timeout: 4000 } as never);
    return () => cic(id);
  }, []);
  const [market] = useLoad<Market>((a) => a.market(scope), mtab === "skills" || skillsOpened ? api : null, scope);
  return (
    <Panel area="a-dock" title="Market" titleId="market-title" note={sample ? <SampleNote>Sample jobs</SampleNote> : undefined}
      actions={<>
        <Tabs<"families" | "skills"> idPrefix="market" label="Market view" value={mtab} onChange={setMtab}
          tabs={[{ id: "families", label: "Families" }, { id: "skills", label: "Skills" }]} />
        {/* Mounted always and only hidden: mounting it with the Skills tab ran its measuring layout effect mid-reveal,
            a forced layout of 29 ms at 6x CPU. Its ResizeObserver measures after the browser's own layout instead. */}
        <span className={mtab === "skills" ? "contents" : "hidden"} {...offProps(mtab !== "skills")}>
          <Segment label="Jobs counted" value={scope} onChange={(v) => setScope(v as MarketScope)}
            items={[{ value: "seen", label: "All seen" }, { value: "kept", label: "Kept" }, { value: "shortlist", label: "Shortlist" }]} />
        </span>
      </>}>
      <div className="relative min-h-0 flex-1 flex flex-col">
      {/* Both panels stay mounted once opened and the idle one is only collapsed (content-visibility: hidden keeps its
          layout): coming back to Families from display:none restyled 140 chips, a 54 to 71 ms frame at 6x CPU. */}
      <div {...tabPanelProps("market", "families")} {...offProps(mtab !== "families")} className={`mk-panel scroll${mtab !== "families" ? " is-off" : ""}`} tabIndex={0} aria-label="Role families">
        <RoleFamilies api={api} />
      </div>
      {(mtab === "skills" || skillsOpened) && (
      <div {...tabPanelProps("market", "skills")} {...offProps(mtab !== "skills")} className={`mk-panel scroll${mtab !== "skills" ? " is-off" : ""}`} tabIndex={0} aria-label="Market">
        <SkillsBody market={market} load={api.marketNext} want={want} pick={pickSkill} />
      </div>
      )}
      </div>
    </Panel>
  );
}

/** The Market's skill table with "what to add next" above it. */
const SkillsBody = memo(function SkillsBody({ market, load, want, pick }: { market: ReturnType<typeof useLoad<Market>>[0]; load(): Promise<MarketNext>; want?(skill: string): Promise<void>; pick(s: MarketSkill): void }) {
  const skills = market.state === "ready" ? market.data.skills : [];
  const top = Math.max(1, ...skills.map((s) => s.companies));
  return (
      <>
        <NextSkills load={load} bare want={want} />
        <h3 className="t-label m-0 px-4 pt-2">Every skill asked for</h3>
        {market.state === "error" && <p role="alert" className="t-meta m-0 p-4 text-fault">Couldn't load the market: {market.message}</p>}
        {market.state === "ready" && skills.length === 0 && <p className="t-meta m-0 p-4">No skills yet in this set of jobs.</p>}
        {skills.length > 0 && (
          <table className="dtable">
            <caption className="sr-only">Skills by companies asking. Pick one to search for the jobs asking.</caption>
            <thead><tr><th scope="col">Skill</th><th scope="col">Companies asking</th><th scope="col" className="r hide-phone">Postings</th><th scope="col">Your CV</th></tr></thead>
            <tbody>
              {skills.map((s) => (
                <tr key={s.skill}>
                  <td><button type="button" className="linkbtn t-body font-semibold" onClick={() => pick(s)} aria-label={`Show the ${s.jobs} jobs asking for ${s.skill}`}>{s.skill}</button></td>
                  <td className="w-[40%] min-w-[110px]">
                    <span className="flex items-center gap-2">
                      <span className="block h-[6px] flex-1 bg-tint" aria-hidden="true"><span className="block h-full" style={{ width: `${(s.companies / top) * 100}%`, background: s.covered ? "var(--match)" : "var(--primary)" }} /></span>
                      <span className="t-data w-6 text-right">{s.companies}</span>
                    </span>
                  </td>
                  <td className="r t-data hide-phone">{s.jobs}{s.repeat && <span className="pill below t-label ml-2" title="Asked by two or more companies">repeat</span>}</td>
                  <td><span className={`pill t-label ${s.covered ? "match" : "below"}`}>{s.covered ? "Covered" : "Not covered"}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </>
  );
});
