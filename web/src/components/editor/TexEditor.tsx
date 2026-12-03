import { forwardRef, memo, useEffect, useImperativeHandle, useRef } from "react";
import { Compartment, EditorState, RangeSetBuilder, StateEffect, StateField } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, drawSelection, keymap, lineNumbers } from "@codemirror/view";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { HighlightStyle, StreamLanguage, syntaxHighlighting } from "@codemirror/language";
import { searchKeymap } from "@codemirror/search";
import { stex } from "@codemirror/legacy-modes/mode/stex";
import { tags as t } from "@lezer/highlight";

export interface TexEditorHandle {
  /** Replaces the whole document (restore, view a version, back to the draft). Not an undo step across. */
  setDoc(tex: string): void;
  getDoc(): string;
  goTo(line: number): void;
}

interface Props {
  initial: string;
  /**
   * Called on every change with a reader for the document. Reading is deferred because flattening a long
   * source on every keystroke is measurable on a slow CPU; callers read when they need the text.
   */
  onChange(read: () => string): void;
  readOnly?: boolean;
  errorLine?: number | null;
  label: string;
}

const setError = StateEffect.define<number | null>();
const errorField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    deco = deco.map(tr.changes);
    for (const e of tr.effects) {
      if (!e.is(setError)) continue;
      const b = new RangeSetBuilder<Decoration>();
      if (e.value !== null && e.value >= 1 && e.value <= tr.state.doc.lines) {
        b.add(tr.state.doc.line(e.value).from, tr.state.doc.line(e.value).from, Decoration.line({ class: "cm-tex-error" }));
      }
      deco = b.finish();
    }
    return deco;
  },
  provide: (f) => EditorView.decorations.from(f),
});

// The legacy stex mode names its tokens tag (commands), keyword (environment names), atom, builtin and so on.
const texHighlight = HighlightStyle.define([
  { tag: t.tagName, color: "var(--publish-text)" },
  { tag: t.keyword, color: "var(--embed-text)", fontWeight: "600" },
  { tag: [t.atom, t.standard(t.name)], color: "var(--route-text)" },
  { tag: [t.string, t.number], color: "var(--match-text)" },
  { tag: t.comment, color: "var(--ink-soft)", fontStyle: "italic" },
  { tag: t.bracket, color: "var(--ink-soft)" },
  { tag: t.invalid, color: "var(--fault-text)" },
]);

// Colours come from the app's tokens, so light and dark both follow the theme switch without a reconfigure.
const theme = EditorView.theme({
  "&": { height: "100%", backgroundColor: "var(--panel)", color: "var(--ink-strong)", fontSize: "13px" },
  ".cm-scroller": { fontFamily: "var(--font-data)", lineHeight: "20px" },
  ".cm-content": { caretColor: "var(--ink-strong)", padding: "8px 0" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: "var(--ink-strong)", borderLeftWidth: "2px" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection": { backgroundColor: "var(--select) !important" },
  ".cm-activeLine": { backgroundColor: "var(--tint)" },
  ".cm-gutters": { backgroundColor: "var(--panel)", color: "var(--ink-soft)", borderRight: "1px solid var(--line-soft)" },
  ".cm-activeLineGutter": { backgroundColor: "var(--tint)", color: "var(--ink-strong)" },
  ".cm-lineNumbers .cm-gutterElement": { padding: "0 8px 0 12px", fontVariantNumeric: "tabular-nums" },
  ".cm-tex-error": { backgroundColor: "var(--fault-tint)", boxShadow: "inset 2px 0 0 var(--fault)" },
  ".cm-matchingBracket": { backgroundColor: "var(--select)", outline: "1px solid var(--select-ring)" },
  ".cm-selectionMatch": { backgroundColor: "var(--tint)" },
  "&.cm-focused": { outline: "none" },
  ".cm-panels": { backgroundColor: "var(--panel)", color: "var(--ink-strong)", borderBottom: "1px solid var(--line-soft)" },
});

export const TexEditor = memo(forwardRef<TexEditorHandle, Props>(function TexEditor({ initial, onChange, readOnly = false, errorLine = null, label }, ref) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const ro = useRef(new Compartment());
  const change = useRef(onChange);
  change.current = onChange;
  const silent = useRef(false);

  useEffect(() => {
    const v = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: initial,
        extensions: [
          // No active-line highlight, bracket matching or selection matches: each re-decorates on every
          // keystroke, and a 6x-throttled trace showed keystrokes past one frame with them on.
          lineNumbers(), history(), drawSelection(),
          StreamLanguage.define(stex), syntaxHighlighting(texHighlight), theme, errorField,
          EditorView.lineWrapping, ro.current.of(EditorState.readOnly.of(readOnly)),
          keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap, indentWithTab]),
          EditorView.contentAttributes.of({ "aria-label": label, spellcheck: "false" }),
          EditorView.updateListener.of((u) => { if (u.docChanged && !silent.current) { const d = u.state.doc; change.current(() => d.toString()); } }),
        ],
      }),
    });
    view.current = v;
    return () => { v.destroy(); view.current = null; };
    // The view is made once; later props go through compartments and effects below.
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => { view.current?.dispatch({ effects: ro.current.reconfigure(EditorState.readOnly.of(readOnly)) }); }, [readOnly]);
  useEffect(() => { view.current?.dispatch({ effects: setError.of(errorLine) }); }, [errorLine]);

  useImperativeHandle(ref, () => ({
    setDoc(tex) {
      const v = view.current;
      if (!v || v.state.doc.toString() === tex) return;
      silent.current = true;
      v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: tex } });
      silent.current = false;
    },
    getDoc: () => view.current?.state.doc.toString() ?? "",
    goTo(line) {
      const v = view.current;
      if (!v || line < 1 || line > v.state.doc.lines) return;
      const at = v.state.doc.line(line).from;
      v.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: "center" }) });
      v.focus();
    },
  }), []);

  return <div ref={host} className="tex-editor" data-testid="tex-editor" />;
}));
