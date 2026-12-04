import { Help } from "../bits/Help";
import { useEffect, useId, useRef, useState } from "react";
import type { JobsApi, CoverKit, SentenceCheck } from "../../lib/jobsapi";
import type { JobEvent } from "../../lib/jobtypes";
import type { Weights } from "../../lib/types";
import { FitRadar } from "../FitRadar";
import { buildPacket, copy, coverSpokes, docCopyUrl, heldFacts, instructionBlock, letterHtml } from "./handoff";

const MODELS = [
  { name: "Claude", url: "https://claude.ai/new" },
  { name: "ChatGPT", url: "https://chatgpt.com/" },
];

/**
 * JR-52: cover letters with the owner's own Claude or ChatGPT. Copy one packet (saved prompt, example letter,
 * CV, the job, what we hold) and open the model in a new tab; paste the finished letter back for the claim
 * check; then open a copy of the Docs template and paste it formatted. No Google permission is asked for.
 */
export function CoverHandoff({ api, eventId, job, onRelease, paste = 0 }: {
  api: JobsApi; eventId: string; job: JobEvent;
  /** Bumped by the writer's "Write it myself" (letters used): opens the letter box to write or paste into. */
  paste?: number;
  /** Called when a spider drag ends; the in-app writer reopens only if its dials changed. */
  onRelease?(w: Weights): void;
}) {
  const [weights, setWeights] = useState<Weights>({});
  const [spider, setSpider] = useState(false);
  const wRef = useRef<Weights>({});
  const [kit, setKit] = useState<CoverKit>({ prompt: "", example: "", doc_template: "" });
  const [draft, setDraft] = useState<CoverKit | null>(null);
  const [said, setSaid] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [letter, setLetter] = useState("");
  const [checks, setChecks] = useState<SentenceCheck[] | null>(null);
  const [busy, setBusy] = useState(false);
  // final-5: seven controls showed at once. Two steps instead: send (the two copies, with prompt and tone one toggle
  // away), then bring the letter back (its box and actions open on "Paste its letter").
  const [tune, setTune] = useState(false);
  const [back, setBack] = useState(false);
  useEffect(() => { if (paste > 0) setBack(true); }, [paste]);
  const ids = { prompt: useId(), example: useId(), file: useId(), doc: useId(), letter: useId() };

  useEffect(() => { api.coverKit().then(setKit, () => {}); }, [api]);

  const fail = (e: unknown) => setErr(e instanceof Error ? e.message : "That didn't work.");
  const handOff = async (url: string, name: string) => {
    setErr(null);
    // Opened first, inside the click, so the browser does not block the tab.
    const tab = window.open(url, "_blank", "noopener");
    try {
      const cv = await api.cvSource();
      await copy(buildPacket({ prompt: kit.prompt, example: kit.example, cv, job, held: heldFacts(job), weights }));
      setSaid(`Copied. Paste it into ${name}${tab ? " in the new tab" : ""}.`);
    } catch (e) { fail(e); }
  };
  const save = async () => {
    if (!draft) return;
    setErr(null);
    try { setKit(await api.setCoverKit(draft)); setDraft(null); setSaid("Saved."); } catch (e) { fail(e); }
  };
  // Cover v2: an uploaded example letter is saved at once (privately); its text fills the example field.
  const upload = async (file: File | undefined) => {
    if (!file || !draft) return;
    setErr(null);
    try {
      const k = await api.setCoverExample(file);
      setKit(k); setDraft({ ...draft, example: k.example, example_file: k.example_file }); setSaid(`Read ${file.name}.`);
    } catch (e) { fail(e); }
  };
  const removeExample = async () => {
    if (!draft) return;
    setErr(null);
    try { const k = await api.deleteCoverExample(); setKit(k); setDraft({ ...draft, example: "", example_file: undefined }); setSaid("Example removed."); } catch (e) { fail(e); }
  };
  const check = async () => {
    setErr(null); setBusy(true);
    try { setChecks((await api.checkCover(eventId, letter)).checks); } catch (e) { fail(e); } finally { setBusy(false); }
  };
  const flagged = checks?.filter((c) => !c.supported) ?? [];

  return (
    <section aria-label="Own model" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Help label="the copy">One copy holds your prompt, example letter, CV and this job. It goes from this page to your clipboard only. Paste the letter your model writes back here to check its claims.</Help>
        {MODELS.map((m) => (
          <button key={m.name} type="button" className="btn t-tab" onClick={() => void handOff(m.url, m.name)}>Copy for {m.name}</button>
        ))}
        <button type="button" className="btn ghost t-tab" aria-expanded={tune} onClick={() => setTune((v) => !v)}>Prompt and tone</button>
      </div>
      {tune && (
        <div className="flex flex-wrap items-center gap-2 border-l pl-3" style={{ borderColor: "var(--line-soft)" }}>
          <button type="button" className="btn t-tab" aria-expanded={!!draft} onClick={() => setDraft(draft ? null : { ...kit })}>
            {kit.prompt ? "Edit prompt" : "Set your prompt"}
          </button>
          <button type="button" className="btn t-tab" aria-pressed={spider} onClick={() => setSpider((v) => !v)}>{spider ? "Hide spider" : "Tone spider"}</button>
        </div>
      )}
      {spider && (
        <div className="flex flex-col gap-2">
          <FitRadar concepts={coverSpokes(job)} weights={weights} room={110}
            onChange={(w) => { wRef.current = w; setWeights(w); }}
            onDragEnd={() => onRelease?.(wRef.current)} />
          <p className="t-eyebrow m-0">Copied instructions</p>
          <pre className="t-meta m-0 whitespace-pre-wrap" aria-live="polite" data-testid="instruction-block">{instructionBlock(kit.prompt, weights, job)}</pre>
          <div><button type="button" className="btn ghost t-tab" onClick={() => { wRef.current = {}; setWeights({}); onRelease?.({}); }}>Reset spider</button></div>
        </div>
      )}
      {draft && (
        <form className="flex flex-col gap-2" onSubmit={(e) => { e.preventDefault(); void save(); }}>
          <label htmlFor={ids.prompt} className="t-eyebrow">Your prompt</label>
          <textarea id={ids.prompt} className="field t-body" rows={4} value={draft.prompt} aria-describedby={`${ids.prompt}-hint`} onChange={(e) => setDraft({ ...draft, prompt: e.target.value })} />
          <p id={`${ids.prompt}-hint`} className="t-meta m-0">Private. The claim check still holds.</p>
          <label htmlFor={ids.example} className="t-eyebrow">Example letter</label>
          <textarea id={ids.example} className="field t-body" rows={5} value={draft.example} onChange={(e) => setDraft({ ...draft, example: e.target.value })} />
          <div className="flex flex-wrap items-center gap-2">
            <label htmlFor={ids.file} className="btn ghost t-tab" title=".txt, .md or .docx">Upload example</label>
            <input id={ids.file} type="file" className="sr-only" accept=".txt,.md,.docx,text/plain,text/markdown,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
              onChange={(e) => { void upload(e.target.files?.[0]); e.target.value = ""; }} />
            {kit.example_file && kit.example === draft.example && (
              <>
                <span className="t-meta">From {kit.example_file}</span>
                <button type="button" className="btn ghost t-tab" onClick={() => void removeExample()}>Remove example</button>
              </>
            )}
          </div>
          <label htmlFor={ids.doc} className="t-eyebrow">Docs template</label>
          <input id={ids.doc} className="field t-data" value={draft.doc_template} placeholder="https://docs.google.com/document/d/..." onChange={(e) => setDraft({ ...draft, doc_template: e.target.value })} />
          <div><button type="submit" className="btn t-tab">Save</button></div>
        </form>
      )}
      {!back ? (
        <div><button type="button" className="btn t-tab" aria-expanded={false} onClick={() => setBack(true)}>Paste its letter</button></div>
      ) : (<>
      <label htmlFor={ids.letter} className="t-eyebrow">Paste letter</label>
      <textarea id={ids.letter} className="field t-body" rows={6} value={letter} autoFocus onChange={(e) => { setLetter(e.target.value); setChecks(null); }} />
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className="btn t-tab" disabled={busy || !letter.trim()} onClick={() => void check()}>{busy ? "Checking" : "Check claims"}</button>
        {kit.doc_template && <a className="btn t-tab" href={docCopyUrl(kit.doc_template)} target="_blank" rel="noopener noreferrer">Open template</a>}
        <button type="button" className="btn t-tab" disabled={!letter.trim()}
          onClick={() => copy(letter.trim(), letterHtml(letter)).then(() => setSaid("Copied with paragraphs. Paste it into the Doc."), fail)}>Copy formatted</button>
      </div>
      </>)}
      {checks && (
        <div role="status" className="flex flex-col gap-1">
          <p className="t-body m-0">{flagged.length === 0 ? `All ${checks.length} sentences are backed by your CV or the ad.` : `${flagged.length} of ${checks.length} sentences are not backed by your CV or the ad:`}</p>
          {flagged.length > 0 && (
            <ul className="m-0 pl-5">
              {flagged.map((c, i) => <li key={i} className="t-body"><u className="cover-unsupported">{c.text}</u> <span className="t-meta">({c.unsupported.join(", ")})</span></li>)}
            </ul>
          )}
        </div>
      )}
      {said && !err && <p className="t-meta m-0" role="status">{said}</p>}
      {err && <p className="t-meta m-0 text-fault" role="alert">{err}</p>}
    </section>
  );
}
