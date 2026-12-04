import { memo, startTransition, useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import type { Profile } from "../../lib/jobtypes";
import { CompileFailure, isNetworkError, plainError, type CvEditorApi, type CvVersion, type CvVersions, type Preview } from "./client";
import { createCompileLoop, type LoopState } from "./compileLoop";
import { PdfView, type PageRenderer } from "./PdfView";
import { TexEditor, type TexEditorHandle } from "./TexEditor";
import "./editor.css";

type Status =
  | { k: "starting" }
  | { k: "ok"; pages: number; ms: number }
  | { k: "error"; line: number | null; text: string }
  | { k: "down"; text: string };

interface Props {
  api: CvEditorApi;
  /** A save or restore re-read the CV: the profile (bullets, skills) changed with it. */
  onProfile?(p: Profile): void;
  renderer?: PageRenderer;
  /** Pause before a compile, in ms. */
  delay?: number;
}

const when = (iso: string) => new Date(iso).toLocaleString(undefined, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

/**
 * Overleaf-style source editor with a live preview. The editor never waits on the network: each change goes to
 * the compile loop (500 ms pause, one compile in flight, newest source wins) and the paper swaps when the new PDF
 * is drawn. A source that does not compile keeps the last good paper up and marks the line TeX stopped on.
 */
export default function CvEditor({ api, onProfile, renderer, delay = 500 }: Props) {
  const [initial, setInitial] = useState<string | null>(null);
  const [loadErr, setLoadErr] = useState("");
  const [pdf, setPdf] = useState<ArrayBuffer | null>(null);
  const [loop, setLoopState] = useState<LoopState>("idle");
  const [status, setStatus] = useState<Status>({ k: "starting" });
  const [versions, setVersions] = useState<CvVersions>({ active: "", versions: [] });
  const [viewing, setViewing] = useState<(CvVersion & { tex: string }) | null>(null);
  const viewingRef = useRef(false);
  viewingRef.current = viewing !== null;
  const [dirty, setDirty] = useState(false);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState<"" | "save" | "restore" | "view">("");
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const editor = useRef<TexEditorHandle>(null);
  const saved = useRef("");
  const draft = useRef("");
  const lastMs = useRef(0);
  const nameId = useId();

  const compileLoop = useMemo(() => createCompileLoop<Preview>({
    delay,
    compile: (tex, signal) => api.preview(tex, signal),
    onResult: (r, tex) => {
      lastMs.current = r.ms;
      startTransition(() => setPdf(r.pdf));
      // Exact dirty check, once per compile rather than per keystroke (typing back to the saved text clears it).
      if (!viewingRef.current) setDirty(tex !== saved.current);
    },
    onError: (e) => {
      if (e instanceof CompileFailure) {
        const first = e.errors[0]?.replace(/^!\s*/, "") || (e.code === "timeout" ? "It took over 10 seconds to compile." : e.message);
        setStatus({ k: "error", line: e.line, text: first });
      } else {
        setStatus({ k: "down", text: isNetworkError(e instanceof Error ? e.message : "") ? "Couldn't reach Wavelength. Check your connection; the preview updates when you type again." : "The compiler did not answer." });
      }
    },
    // Status updates render as a transition, so a keystroke that starts the pause never waits on React.
    onState: (st) => startTransition(() => setLoopState(st)),
  }), [api, delay]);
  useEffect(() => () => compileLoop.dispose(), [compileLoop]);

  const reloadVersions = useCallback(() => api.versions().then(setVersions, () => undefined), [api]);

  useEffect(() => {
    let live = true;
    // Start a latex instance while the source loads: min-instances is 0, so a cold one costs seconds.
    void api.warm();
    Promise.all([api.source(), api.versions()]).then(([tex, vs]) => {
      if (!live) return;
      saved.current = draft.current = tex;
      setVersions(vs);
      setInitial(tex);
      compileLoop.now(tex);
    }, (e: unknown) => live && setLoadErr(plainError(e, "Could not load your CV source.")));
    return () => { live = false; };
  }, [api, compileLoop]);

  // Leaving with unsaved edits: the browser asks first. Drafts are not kept anywhere else (the CV is private).
  useEffect(() => {
    if (!dirty) return;
    const stop = (e: BeforeUnloadEvent) => { e.preventDefault(); };
    window.addEventListener("beforeunload", stop);
    return () => window.removeEventListener("beforeunload", stop);
  }, [dirty]);

  // Per keystroke: store the reader and mark dirty; nothing reads the text until the pause ends.
  const read = useRef<(() => string) | null>(null);
  const onChange = useCallback((r: () => string) => {
    read.current = r;
    compileLoop.push(() => current());
    setDirty((was) => was || true);
  }, [compileLoop]); // eslint-disable-line react-hooks/exhaustive-deps
  // The draft's text, flattened once per change (the reader is replaced on the next keystroke).
  const current = () => {
    if (read.current) { draft.current = read.current(); read.current = null; }
    return draft.current;
  };

  const save = async () => {
    if (busy || viewing) return;
    const tex = current();
    if (tex === saved.current) { setDirty(false); return; }
    setBusy("save");
    setNote(null);
    try {
      const r = await api.save(tex, name.trim());
      saved.current = tex;
      setDirty(current() !== tex);
      setName("");
      if (r.profile) onProfile?.(r.profile);
      setNote({ ok: true, text: r.created ? "Saved. Jobs are now scored against this version." : "No changes since the last version." });
      void reloadVersions();
    } catch (e) {
      setNote({ ok: false, text: `Not saved: ${plainError(e)}. Your edits are still here; press Save version again.` });
    } finally {
      setBusy("");
    }
  };

  const view = async (v: CvVersion) => {
    setBusy("view");
    setNote(null);
    try {
      const full = await api.version(v.id);
      if (!viewing) current();
      setViewing(full);
      editor.current?.setDoc(full.tex);
      compileLoop.now(full.tex);
    } catch (e) {
      setNote({ ok: false, text: `Could not open that version: ${plainError(e)}.` });
    } finally {
      setBusy("");
    }
  };

  const backToDraft = () => {
    setViewing(null);
    editor.current?.setDoc(draft.current);
    compileLoop.now(draft.current);
  };

  const restore = async (v: CvVersion) => {
    setBusy("restore");
    setNote(null);
    try {
      const tex = viewing?.id === v.id ? viewing.tex : (await api.version(v.id)).tex;
      const r = await api.restore(v.id);
      saved.current = draft.current = tex;
      read.current = null;
      setViewing(null);
      setDirty(false);
      editor.current?.setDoc(tex);
      compileLoop.now(tex);
      onProfile?.(r.profile);
      setNote({ ok: true, text: `Restored ${v.name || "the version from " + when(v.created_at)}. Jobs are scored against it again.` });
      void reloadVersions();
    } catch (e) {
      setNote({ ok: false, text: `Not restored: ${plainError(e)}.` });
    } finally {
      setBusy("");
    }
  };

  // Stable handlers keep the memoised Versions list out of renders the status chip causes.
  const actions = useRef({ view, restore });
  actions.current = { view, restore };
  const onView = useCallback((v: CvVersion) => void actions.current.view(v), []);
  const onRestore = useCallback((v: CvVersion) => void actions.current.restore(v), []);
  const onDrawn = useCallback((pages: number) => setStatus({ k: "ok", pages, ms: lastMs.current }), []);

  if (loadErr) return <p className="t-meta m-0 text-fault" role="alert">Could not open the editor: {loadErr}</p>;
  if (initial === null) return <p className="t-meta m-0" role="status">Loading your .tex source.</p>;

  const busyCompile = loop !== "idle";
  const errorLine = status.k === "error" ? status.line : null;
  return (
    <div className="cv-editor" onKeyDown={(e) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") { e.preventDefault(); void save(); } }}>
      <div className="cv-editor-bar">
        <StatusChip status={status} compiling={busyCompile} hasPaper={pdf !== null} onLine={(n) => editor.current?.goTo(n)} />
        {viewing ? (
          <div className="cv-editor-actions">
            <button type="button" className="btn primary" disabled={busy !== ""} onClick={() => void restore(viewing)}>{busy === "restore" ? "Restoring" : "Restore this version"}</button>
            <button type="button" className="btn" onClick={backToDraft} disabled={busy !== ""}>Back to my draft</button>
          </div>
        ) : (
          <form className="cv-editor-actions" onSubmit={(e) => { e.preventDefault(); void save(); }}>
            <label htmlFor={nameId} className="sr-only">Version name (optional)</label>
            <input id={nameId} className="field cv-name" maxLength={80} placeholder="Name this version (optional)" value={name} onChange={(e) => setName(e.target.value)} />
            <button type="submit" className="btn primary" disabled={!dirty || busy !== ""} title="Save version (Ctrl+S or Cmd+S)">
              {busy === "save" ? "Saving and re-reading" : "Save version"}
            </button>
          </form>
        )}
      </div>
      {viewing && (
        <p className="cv-viewing t-meta m-0" role="status">
          Viewing <b>{viewing.name || "an unnamed version"}</b>, saved {when(viewing.created_at)}. Read only; your draft is kept.
        </p>
      )}
      {note && <p className={`t-meta m-0 ${note.ok ? "" : "text-fault"}`} role={note.ok ? "status" : "alert"}>{note.text}</p>}
      <div className="cv-editor-split">
        <div className="cv-editor-source">
          <TexEditor ref={editor} initial={initial} onChange={onChange} readOnly={!!viewing} errorLine={errorLine} label="CV LaTeX source" />
        </div>
        <PdfView pdf={pdf} label="Your CV as it prints, updated as you type" renderer={renderer} onDrawn={onDrawn} />
      </div>
      <Versions list={versions} viewing={viewing?.id ?? null} busy={busy !== ""} onView={onView} onRestore={onRestore} />
    </div>
  );
}

function StatusChip({ status, compiling, hasPaper, onLine }: { status: Status; compiling: boolean; hasPaper: boolean; onLine(n: number): void }) {
  let body;
  if (compiling) body = <span className="cv-dot is-busy">Compiling</span>;
  else if (status.k === "starting") body = <span className="cv-dot is-busy">Starting the compiler</span>;
  else if (status.k === "ok") {
    body = (
      <span className="cv-dot is-ok">
        Up to date · {status.pages} page{status.pages === 1 ? "" : "s"}{status.pages > 1 ? " (a CV usually fits on one)" : ""} · <span className="tabular-nums">{status.ms} ms</span>
        {status.ms > 3000 ? " (the compiler was starting)" : ""}
      </span>
    );
  } else {
    const kept = hasPaper ? " Showing the last good version." : "";
    body = (
      <span className="cv-dot is-error">
        {status.k === "error" && status.line !== null
          ? <><button type="button" className="cv-line" onClick={() => onLine(status.line!)}>Line {status.line}</button>: {status.text}</>
          : status.text}
        {kept}
      </span>
    );
  }
  return <p className="cv-status t-meta m-0" role="status" aria-live="polite" data-testid="cv-status">{body}</p>;
}

const Versions = memo(function Versions({ list, viewing, busy, onView, onRestore }: {
  list: CvVersions; viewing: string | null; busy: boolean; onView(v: CvVersion): void; onRestore(v: CvVersion): void;
}) {
  const [open, setOpen] = useState(false);
  const n = list.versions.length;
  return (
    <section className="cv-versions" aria-label="Saved versions">
      <button type="button" className="cv-versions-head" aria-expanded={open} onClick={() => setOpen(!open)}>
        <span className="t-eyebrow">Versions</span>
        <span className="t-meta">{n === 0 ? "none saved yet" : `${n} saved · the last 50 are kept`}</span>
      </button>
      {open && n > 0 && (
        <ol className="cv-versions-list">
          {list.versions.map((v) => {
            const active = v.id === list.active;
            return (
              <li key={v.id} className={viewing === v.id ? "is-viewing" : ""}>
                <span className="cv-v-name">{v.name || "Unnamed"}</span>
                <span className="t-meta tabular-nums">{when(v.created_at)}</span>
                {active ? <span className="cv-v-active">Scored</span> : <span />}
                <span className="cv-v-actions">
                  <button type="button" className="btn ghost" disabled={busy || viewing === v.id} onClick={() => onView(v)}>View</button>
                  <button type="button" className="btn ghost" disabled={busy || active} onClick={() => onRestore(v)}>Restore</button>
                </span>
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
});
