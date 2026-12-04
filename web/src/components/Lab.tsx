import { useCallback, useEffect, useMemo, useState } from "react";
import { loadDemoRuns } from "../lib/demo";
import { useRuns } from "../lib/hooks";
import { useSession } from "../lib/session";
import { defaultForm, MODES, toRunConfig, validate, WORKERS, type LabForm } from "../lib/labform";
import type { FaultKind, Run } from "../lib/types";
import { Figure, Mark, Scrub, Working } from "./bits";
import { Chart, type Series } from "./Chart";
import { IsoGrid, Panel, SampleNote, Tabs, tabPanelProps } from "./shell/Panel";

type Metric = "latency" | "messages" | "recall";
const modeName = (r: Run) => `${r.config.mode}${r.config.k ? ` k=${r.config.k}` : ""}`;
const pct = (a: number, b: number) => Math.round((1 - a / b) * 100);

/** The finding, stated from the numbers: what the fastest run bought and what it cost against the baseline. */
export function finding(done: Run[]): string | null {
  const rs = done.filter((r) => r.results);
  if (rs.length < 2) return rs[0] ? `${modeName(rs[0])}: p95 ${rs[0].results!.p95_ms.toFixed(0)} ms, recall ${rs[0].results!.recall_vs_exact.toFixed(3)}.` : null;
  const base = [...rs].reverse().find((r) => r.config.mode === "sharded") ?? rs[0];
  const fast = [...rs].sort((a, b) => a.results!.p95_ms - b.results!.p95_ms)[0];
  const b = base.results!, f = fast.results!;
  if (fast === base) return `Sharded is the fastest at p95 (${b.p95_ms.toFixed(0)} ms) and keeps recall at ${b.recall_vs_exact.toFixed(3)}.`;
  const head = `Sharded keeps recall at ${b.recall_vs_exact.toFixed(3)}; ${modeName(fast)} is ${pct(f.p95_ms, b.p95_ms)}% faster at p95`;
  return f.recall_vs_exact < 1 ? `${head} and misses ${Math.round((1 - f.recall_vs_exact) * 100)}% of matches.` : `${head} with recall ${f.recall_vs_exact.toFixed(3)}.`;
}

function useLabRuns() {
  const { runs, state } = useRuns();
  const [sample, setSample] = useState<Run[] | null>(null);
  // Public visitors must never see "No finished runs yet": fall back to the shipped runs, labelled sample.
  useEffect(() => {
    const fill = () => loadDemoRuns().then((d) => setSample(d.runs)).catch(() => {});
    if ((state === "ready" && runs.length === 0) || state === "error") { fill(); return; }
    // A listener that never answers (no Firestore reachable) would leave the stage empty, so give it 4 s.
    if (state === "loading") { const t = setTimeout(fill, 4000); return () => clearTimeout(t); }
  }, [state, runs.length]);
  const live = runs.length > 0;
  return { runs: live ? runs : sample ?? [], sample: !live && !!sample, state };
}

export function Lab() {
  const { role, api } = useSession();
  const { runs, sample, state } = useLabRuns();
  const owner = role === "owner";
  const [listTab, setListTab] = useState<"runs" | "new">(owner ? "new" : "runs");
  useEffect(() => { if (owner) setListTab("new"); }, [owner]);
  const [metric, setMetric] = useState<Metric>("latency");
  const done = useMemo(() => runs.filter((r) => r.status === "done" && r.results).sort((a, b) => (a.started_at ?? "").localeCompare(b.started_at ?? "")), [runs]);
  const [sel, setSel] = useState<number | undefined>(undefined);
  const selIdx = sel ?? (done.length ? done.length - 1 : undefined);
  const selRun = selIdx !== undefined ? done[selIdx] : undefined;
  const active = runs.find((r) => r.status !== "done");

  const x = useMemo(() => done.map((_, i) => i + 1), [done]);
  const xLabels = useMemo(() => done.map((r) => modeName(r)), [done]);
  const pick = (f: (r: Run) => number | null | undefined) => done.map((r) => f(r) ?? null);
  const series = useMemo<Record<Metric, Series[]>>(() => ({
    latency: [
      { label: "p50", color: "var(--series-1)", values: pick((r) => r.results?.p50_ms) },
      { label: "p95", color: "var(--active)", values: pick((r) => r.results?.p95_ms) },
      { label: "p99", color: "var(--ink-strong)", values: pick((r) => r.results?.p99_ms) },
    ],
    messages: [{ label: "msgs/event", color: "var(--active)", values: pick((r) => r.results?.msgs_per_event) }],
    recall: [{ label: "recall", color: "var(--match)", values: pick((r) => r.results?.recall_vs_exact) }],
  }), [done]); // eslint-disable-line react-hooks/exhaustive-deps
  const titles: Record<Metric, string> = { latency: "Latency per run", messages: "Messages per event", recall: "Recall vs exact" };
  const onSelect = useCallback((i: number) => setSel(i), []);
  const line = finding(done);

  return (
    <div className="bench">
      <Panel area="a-list" title="Runs" titleId="runs-title"
        actions={<Tabs<"runs" | "new"> idPrefix="lablist" label="Runs list" value={listTab} onChange={setListTab} tabs={[{ id: "runs", label: "Recorded" }, { id: "new", label: "New run" }]} />}>
        {listTab === "runs" ? (
          <div {...tabPanelProps("lablist", "runs")} className="scroll flex-1">
            {sample && <p className="t-meta m-0 border-b px-4 py-2" style={{ borderColor: "var(--line-soft)" }}><SampleNote /> These show the Lab's shape until the owner records real runs.</p>}
            <ul className="m-0 list-none p-0">
              {[...done].reverse().map((r) => {
                const i = done.indexOf(r);
                return (
                  <li key={r.id} className="border-b" style={{ borderColor: "var(--line-soft)" }}>
                    <button type="button" aria-pressed={i === selIdx} onClick={() => setSel(i)} className={`delivery-row grid w-full grid-cols-[20px_minmax(0,1fr)] gap-x-2 border-0 px-4 py-3 text-left ${i === selIdx ? "is-on" : ""}`}>
                      <Mark status="done" size={16} />
                      <span className="t-tab text-ink-strong">{modeName(r)}</span>
                      <span />
                      <span className="t-meta">p95 {r.results!.p95_ms.toFixed(0)} ms · recall {r.results!.recall_vs_exact.toFixed(2)} · {r.results!.msgs_per_event} msgs/event</span>
                    </button>
                  </li>
                );
              })}
              {active && (
                <li className="px-4 py-3"><Working status="working" label={`${active.config.mode} running`} /></li>
              )}
            </ul>
          </div>
        ) : (
          <div {...tabPanelProps("lablist", "new")} className="scroll flex-1 p-4"><RunForm owner={owner} api={api} active={active} /></div>
        )}
      </Panel>

      <section aria-label="Lab stage" className="panel a-stage relative overflow-hidden">
        <div className="relative flex min-h-0 flex-1 flex-col bg-stage">
          <IsoGrid />
          <div className="relative z-[1] flex flex-wrap items-center gap-3 p-3">
            <Tabs<Metric> idPrefix="metric" label="Metric" value={metric} onChange={setMetric}
              tabs={[{ id: "latency", label: "Latency" }, { id: "messages", label: "Messages" }, { id: "recall", label: "Recall" }]} />
            {sample && <SampleNote />}
          </div>
          {line && <p className="t-lede relative z-[1] m-0 max-w-[68ch] px-4 font-semibold text-ink-strong" key={line}>{line}</p>}
          {state === "error" && !sample && <p className="t-meta relative px-4">The runs connection failed.</p>}
          <div {...tabPanelProps("metric", metric)} className="relative z-[1] min-h-0 flex-1 p-4">
            <div className="h-full border bg-panel p-3" style={{ borderColor: "var(--line-soft)" }}>
              <Chart title={titles[metric]} x={x} series={series[metric]} unit={metric === "latency" ? "ms" : undefined} selected={selIdx} onSelect={onSelect} xLabels={xLabels} empty={state === "loading" ? "Loading runs." : undefined} />
            </div>
          </div>
        </div>
      </section>

      <Panel area="a-details" title="Run details" titleId="run-title">
        {!selRun ? <p className="t-meta m-0 p-4">{state === "loading" ? "Loading runs." : "Select a run."}</p> : (
          <div className="scroll swap-in flex-1 p-4" key={selRun.id}>
            <h3 className="t-object caps m-0">{modeName(selRun)}</h3>
            <p className="t-meta m-0 mt-1">{selRun.started_at ? new Date(selRun.started_at).toLocaleString("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }) : ""}{sample && <> · <SampleNote>Sample</SampleNote></>}</p>
            <div className="mt-4 grid grid-cols-2 gap-px border" style={{ background: "var(--line-soft)", borderColor: "var(--line-soft)" }}>
              {[
                ["p95", selRun.results!.p95_ms, 0, " ms"], ["Recall", selRun.results!.recall_vs_exact, 3, ""],
                ["Msgs / event", selRun.results!.msgs_per_event, 1, ""], ["Per second", selRun.results!.throughput_per_s, 1, ""],
              ].map(([k, v, dp, u]) => (
                <div key={k as string} className="bg-panel p-3">
                  <div className="t-label">{k}</div>
                  <div className="t-data mt-1 text-[22px] leading-[28px] text-ink-strong"><Figure value={v as number} decimals={dp as number} suffix={u ? <span className="t-meta ml-1">{(u as string).trim()}</span> : undefined} /></div>
                </div>
              ))}
            </div>
            <dl className="facts mt-4">
              <dt>Events</dt><dd>{selRun.results!.events}</dd>
              <dt>Rate</dt><dd>{selRun.config.rate_per_s} / s</dd>
              <dt>p50 · p99</dt><dd>{selRun.results!.p50_ms.toFixed(0)} · {selRun.results!.p99_ms.toFixed(0)} ms</dd>
              <dt>Degraded</dt><dd>{selRun.results!.degraded_events}</dd>
              <dt>Faults</dt><dd>{selRun.config.faults ? Object.entries(selRun.config.faults).map(([w, f]) => `${w} ${f.kind}`).join(", ") : "none"}</dd>
            </dl>
          </div>
        )}
      </Panel>

      <Panel area="a-dock" title="Recorded runs" titleId="recorded-title" headClass="dock-head"
        actions={<p className="t-meta m-0">Percentiles come from each run's latency histogram, not an average of percentiles.</p>}>
        <div className="scroll flex-1" tabIndex={0} aria-label="Recorded runs table">
          {done.length === 0 ? <p className="t-meta m-0 p-4">{state === "loading" ? "Loading runs." : "No finished runs yet."}</p> : (
            <table className="dtable t-data">
              <caption className="sr-only">Recorded Lab runs{sample ? " (sample, not measured)" : ""}</caption>
              <thead><tr>
                <th scope="col" className="r w-10">No.</th><th scope="col">Mode</th><th scope="col" className="r">Events</th>
                <th scope="col" className="r">p50</th><th scope="col" className="r">p95</th><th scope="col" className="r">p99</th>
                <th scope="col" className="r">Recall</th><th scope="col" className="r">Msgs/event</th><th scope="col" className="r">Degraded</th>
              </tr></thead>
              <tbody>
                {done.map((r, i) => (
                  <tr key={r.id} data-selected={i === selIdx} onClick={() => setSel(i)} className="cursor-pointer">
                    <td className="r">{i + 1}</td>
                    <td><button type="button" aria-pressed={i === selIdx} onClick={(e) => { e.stopPropagation(); setSel(i); }} className="border-0 bg-transparent p-0 text-left">{modeName(r)}</button></td>
                    <td className="r">{r.results!.events}</td>
                    <td className="r">{r.results!.p50_ms.toFixed(0)} ms</td>
                    <td className="r">{r.results!.p95_ms.toFixed(0)} ms</td>
                    <td className="r">{r.results!.p99_ms.toFixed(0)} ms</td>
                    <td className={`r ${r.results!.recall_vs_exact >= 1 ? "text-match-text" : ""}`}>{r.results!.recall_vs_exact.toFixed(3)}</td>
                    <td className="r">{r.results!.msgs_per_event}</td>
                    <td className="r">{r.results!.degraded_events}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Panel>
    </div>
  );
}

function RunForm({ owner, api, active }: { owner: boolean; api: ReturnType<typeof useSession>["api"]; active?: Run }) {
  const [form, setForm] = useState<LabForm>(defaultForm);
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const err = validate(form);
  const start = async () => {
    setBusy(true);
    setMsg(null);
    try {
      const r = await api.startRun(toRunConfig(form));
      setMsg(`Run ${r.id.slice(0, 8)} ${r.status}.`);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : "Could not start the run.");
    } finally {
      setBusy(false);
    }
  };
  const off = !owner || busy;
  return (
    <div className="flex flex-col gap-4">
      {!owner && <p className="t-meta m-0" role="note" id="runs-need">Starting runs needs an allowlisted account. The runs shown were recorded by the owner.</p>}
      <fieldset disabled={off} className="m-0 flex flex-col gap-4 border-0 p-0" aria-describedby={!owner ? "runs-need" : undefined}>
        <label className="flex flex-col gap-1"><span className="t-eyebrow">Mode</span>
          <select value={form.mode} onChange={(e) => setForm({ ...form, mode: e.target.value as LabForm["mode"] })} className="field">
            {MODES.map((m) => <option key={m.id} value={m.id}>{m.label}</option>)}
          </select>
          <span className="t-meta">{MODES.find((m) => m.id === form.mode)?.note}</span>
        </label>
        <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-3">
          {(form.mode === "nearest-k" || form.mode === "bounded") && (
            <><span className="t-eyebrow">k (of 16)</span><Scrub label="k" suffix="" value={form.k} min={1} max={16} step={1} disabled={off} onChange={(k) => setForm({ ...form, k: Math.round(k) })} /></>
          )}
          <span className="t-eyebrow">Rate</span><Scrub label="Rate" suffix="/s" value={form.rate_per_s} min={1} max={200} step={1} disabled={off} onChange={(v) => setForm({ ...form, rate_per_s: Math.round(v) })} />
          <span className="t-eyebrow">Count</span><Scrub label="Count" suffix="" value={form.count} min={1} max={5000} step={10} disabled={off} onChange={(v) => setForm({ ...form, count: Math.round(v) })} />
        </div>
        <div className="flex flex-col gap-2">
          <span className="t-label text-ink-strong">Faults, applied at run start</span>
          {WORKERS.map((w) => (
            <div key={w} className="grid grid-cols-[72px_minmax(0,1fr)_auto] items-center gap-2">
              <span className="t-data">{w}</span>
              <select aria-label={`${w} fault`} value={form.faults[w].kind}
                onChange={(e) => setForm({ ...form, faults: { ...form.faults, [w]: { ...form.faults[w], kind: e.target.value as FaultKind } } })}
                className="field">
                <option value="none">none</option><option value="delay">delay</option><option value="unavailable">unavailable</option>
              </select>
              <Scrub label={`${w} delay ms`} suffix="ms" value={form.faults[w].delay_ms} min={1} max={5000} step={10} disabled={off || form.faults[w].kind !== "delay"}
                onChange={(v) => setForm({ ...form, faults: { ...form.faults, [w]: { ...form.faults[w], delay_ms: Math.round(v) } } })} />
            </div>
          ))}
        </div>
        <button type="button" onClick={() => void start()} disabled={!!err} className="btn primary t-tab self-start">Start run</button>
      </fieldset>
      {err && owner && <p className="t-meta m-0 text-fault" role="alert">{err}</p>}
      {msg && <p className="t-meta m-0" role="status" aria-label="Run message">{msg}</p>}
      {active && (
        <div role="status" aria-label="Run status" className="flex flex-col gap-1">
          <Working status="working" label={`${active.config.mode} running`} />
          <span className="t-data">{active.results ? `${active.results.events} / ${active.config.count} events` : `0 / ${active.config.count} events`}</span>
        </div>
      )}
    </div>
  );
}
