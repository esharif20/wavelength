import { useMemo, useState } from "react";
import { useRuns } from "../lib/hooks";
import { useSession } from "../lib/session";
import { defaultForm, MODES, toRunConfig, validate, WORKERS, type LabForm } from "../lib/labform";
import type { FaultKind, Run } from "../lib/types";
import { Chart, type Series } from "./Chart";

export function Lab() {
  const { role, api } = useSession();
  const { runs, state } = useRuns();
  const [form, setForm] = useState<LabForm>(defaultForm);
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const owner = role === "owner";
  const err = validate(form);
  const active = runs.find((r) => r.status !== "done");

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

  const done = useMemo(() => runs.filter((r) => r.status === "done" && r.results).sort((a, b) => (a.started_at ?? "").localeCompare(b.started_at ?? "")), [runs]);
  const x = useMemo(() => done.map((_, i) => i + 1), [done]);
  const pick = (f: (r: Run) => number | null | undefined) => done.map((r) => f(r) ?? null);
  const latency = useMemo<Series[]>(() => [
    { label: "p50", color: "var(--t2)", values: pick((r) => r.results?.p50_ms) },
    { label: "p95", color: "var(--t3)", values: pick((r) => r.results?.p95_ms) },
    { label: "p99", color: "var(--t4)", values: pick((r) => r.results?.p99_ms) },
  ], [done]); // eslint-disable-line react-hooks/exhaustive-deps
  const msgs = useMemo<Series[]>(() => [{ label: "msgs/event", color: "var(--ink)", values: pick((r) => r.results?.msgs_per_event) }], [done]); // eslint-disable-line react-hooks/exhaustive-deps
  const recall = useMemo<Series[]>(() => [{ label: "recall vs exact", color: "var(--match)", values: pick((r) => r.results?.recall_vs_exact) }], [done]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <div className="grid grid-cols-1 gap-3 lg:h-full lg:min-h-0 lg:grid-cols-[minmax(280px,3fr)_minmax(0,6fr)_minmax(260px,3fr)]">
      <section aria-label="Run settings" tabIndex={0} className="rise min-h-0 overflow-auto bg-panel p-4">
        <h2 className="m-0 mb-2 text-base font-semibold">Run an experiment</h2>
        {!owner && <p className="mt-0 text-sm text-soft" role="note">Starting runs needs an allowlisted account. The recorded runs on the right were measured by the owner.</p>}
        <fieldset disabled={!owner || busy} className="m-0 grid gap-3 border-0 p-0">
          <label className="grid gap-1 text-sm">Mode
            <select value={form.mode} onChange={(e) => setForm({ ...form, mode: e.target.value as LabForm["mode"] })} className="bg-sunken p-2 text-ink">
              {MODES.map((m) => <option key={m.id} value={m.id}>{m.label}</option>)}
            </select>
            <span className="text-xs text-soft">{MODES.find((m) => m.id === form.mode)?.note}</span>
          </label>
          {(form.mode === "nearest-k" || form.mode === "bounded") && (
            <Num label="k (partitions queried, of 16)" v={form.k} onChange={(k) => setForm({ ...form, k })} />
          )}
          <Num label="Rate (events per second)" v={form.rate_per_s} onChange={(rate_per_s) => setForm({ ...form, rate_per_s })} />
          <Num label="Count (events)" v={form.count} onChange={(count) => setForm({ ...form, count })} />
          <div className="grid gap-2">
            <span className="text-sm">Faults (applied at run start, cleared at the end)</span>
            {WORKERS.map((w) => (
              <div key={w} className="grid grid-cols-[6rem_1fr_5rem] items-center gap-2 text-sm">
                <span className="num">{w}</span>
                <select aria-label={`${w} fault`} value={form.faults[w].kind}
                  onChange={(e) => setForm({ ...form, faults: { ...form.faults, [w]: { ...form.faults[w], kind: e.target.value as FaultKind } } })}
                  className="bg-sunken p-1 text-ink">
                  <option value="none">none</option><option value="delay">delay</option><option value="unavailable">unavailable</option>
                </select>
                <input aria-label={`${w} delay ms`} type="number" min={1} value={form.faults[w].delay_ms} disabled={form.faults[w].kind !== "delay"}
                  onChange={(e) => setForm({ ...form, faults: { ...form.faults, [w]: { ...form.faults[w], delay_ms: Number(e.target.value) } } })}
                  className="num w-full bg-sunken p-1 text-ink disabled:opacity-40" />
              </div>
            ))}
          </div>
          <button type="button" onClick={() => void start()} disabled={!!err}
            className="border-0 bg-match-strong px-4 py-2 text-sm font-semibold text-on-match disabled:opacity-50">Start run</button>
        </fieldset>
        {err && owner && <p className="text-sm text-fault" role="alert">{err}</p>}
        {msg && <p className="text-sm" role="status" aria-label="Run message">{msg}</p>}
        {active && (
          <p className="num text-sm" role="status" aria-label="Run status">
            {active.config.mode} · {active.status}
            {active.results ? ` · ${active.results.events} / ${active.config.count} events` : ` · 0 / ${active.config.count} events`}
          </p>
        )}
      </section>

      <section aria-label="Charts" tabIndex={0} className="rise min-h-0 overflow-auto bg-panel p-4" style={{ animationDelay: "70ms" }}>
        {state === "error" && <p className="text-fault">The runs connection failed.</p>}
        <div className="grid gap-4">
          <Chart title="Latency per run" unit="ms" x={x} series={latency} />
          <Chart title="Messages per event" x={x} series={msgs} />
          <Chart title="Recall vs exact" x={x} series={recall} />
        </div>
        <p className="mb-0 mt-3 text-xs text-soft">X axis: finished runs in start order. Percentiles come from the run's latency histogram, not an average of percentiles.</p>
      </section>

      <section aria-label="Recorded runs" tabIndex={0} className="rise min-h-0 overflow-auto bg-panel p-4" style={{ animationDelay: "140ms" }}>
        <h2 className="m-0 mb-2 text-base font-semibold">Recorded runs</h2>
        {done.length === 0 ? <p className="m-0 text-sm text-soft">{state === "loading" ? "Loading runs." : "No finished runs yet."}</p> : (
          <table className="num w-full border-collapse text-xs [&_td]:px-2 [&_td]:py-0.5 [&_th]:px-2 [&_th]:py-1">
            <thead><tr className="text-left text-soft"><th>#</th><th>Mode</th><th className="text-right">p95</th><th className="text-right">Recall</th><th className="text-right">Degraded</th></tr></thead>
            <tbody>
              {done.map((r, i) => (
                <tr key={r.id} title={`rate ${r.config.rate_per_s}/s, count ${r.config.count}${r.config.faults ? ", faults " + Object.keys(r.config.faults).join(",") : ""}`}>
                  <td>{i + 1}</td><td>{r.config.mode}{r.config.k ? ` k=${r.config.k}` : ""}</td>
                  <td className="text-right">{r.results!.p95_ms.toFixed(0)} ms</td>
                  <td className="text-right">{r.results!.recall_vs_exact.toFixed(3)}</td>
                  <td className="text-right">{r.results!.degraded_events}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  );
}

function Num({ label, v, onChange }: { label: string; v: number; onChange(n: number): void }) {
  return (
    <label className="grid gap-1 text-sm">{label}
      <input type="number" value={v} onChange={(e) => onChange(Number(e.target.value))} className="num bg-sunken p-2 text-ink" />
    </label>
  );
}
