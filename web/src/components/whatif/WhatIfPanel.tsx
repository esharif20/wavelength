import { useId, useState, type FormEvent } from "react";
import { Panel } from "../shell/Panel";
import { Figure } from "../bits";
import { parseSkills, type WhatIfResult } from "../../lib/whatif";

/**
 * Market tab: type skills you could add, see how many current jobs would cross your bar if your CV had one
 * bullet naming each. `load` is the POST /whatif call, injected so lane ui decides auth and base URL.
 */
export function WhatIfPanel({ load }: { load(skills: string[]): Promise<WhatIfResult> }) {
  const [skills, setSkills] = useState<string[]>([]);
  const [draft, setDraft] = useState("");
  const [result, setResult] = useState<WhatIfResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputId = useId();

  async function run(next: string[]) {
    setSkills(next);
    if (!next.length) { setResult(null); setError(null); return; }
    setBusy(true); setError(null);
    try { setResult(await load(next)); }
    catch (e) { setError(e instanceof Error ? e.message : "Request failed"); }
    finally { setBusy(false); }
  }
  function add(e: FormEvent) {
    e.preventDefault();
    const fresh = parseSkills(draft, skills);
    setDraft("");
    if (fresh.length) void run([...skills, ...fresh]);
  }

  return (
    <Panel title="What if I add a skill">
      <div className="flex flex-col gap-3" style={{ padding: "var(--pad)" }}>
        <p className="t-meta">Adds one synthetic CV bullet per skill and re-scores the jobs you can see now. Nothing is saved.</p>
        <form onSubmit={add} className="flex items-end gap-2">
          {/* The house input and button, as in Add a spoke (impeccable #27): the label's caps no longer reach the field. */}
          <label htmlFor={inputId} className="flex flex-1 flex-col gap-1"><span className="t-eyebrow">Skills to add</span>
            <input id={inputId} className="field t-body w-full" value={draft} placeholder="Kubernetes, Rust" onChange={(e) => setDraft(e.target.value)} />
          </label>
          <button type="submit" className="btn primary t-tab" disabled={!draft.trim() || busy}>Add</button>
        </form>
        {skills.length > 0 && (
          <ul className="flex flex-wrap gap-2" aria-label="Skills being tried">
            {skills.map((s) => (
              <li key={s} className="pill below">
                <span className="t-data">{s}</span>
                <button type="button" className="btn ghost icon" style={{ width: 18, height: 18 }} aria-label={`Remove ${s}`}
                  onClick={() => void run(skills.filter((x) => x !== s))}>×</button>
              </li>
            ))}
          </ul>
        )}
        <div aria-live="polite">
          {busy && <p className="t-meta">Re-scoring…</p>}
          {error && <p role="alert" className="pill fault t-meta">{error}</p>}
          {!busy && result && (
            <table className="w-full t-data">
              <thead><tr className="t-label"><th scope="col" className="text-left">Skill</th><th scope="col" className="text-right">Would cross your bar</th><th scope="col" className="text-right">At your level</th><th scope="col" className="text-right">A step up</th></tr></thead>
              <tbody>
                {result.skills.map((r) => (
                  <tr key={r.skill}>
                    <th scope="row" className="text-left">{r.skill}</th>
                    <td className="text-right">{r.crosses === 0 ? "No change" : <Figure value={r.crosses} decimals={0} prefix="+" suffix={r.crosses === 1 ? " role" : " roles"} />}</td>
                    <td className="text-right">{r.split.level}</td>
                    <td className="text-right">{r.split.stretch}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </Panel>
  );
}
