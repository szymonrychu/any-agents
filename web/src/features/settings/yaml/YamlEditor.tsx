import { defaultKeymap, indentLess, indentMore } from "@codemirror/commands";
import { yaml } from "@codemirror/lang-yaml";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { linter, lintGutter, setDiagnostics } from "@codemirror/lint";
import type { Diagnostic } from "@codemirror/lint";
import { Annotation, EditorState } from "@codemirror/state";
import type { Range } from "@codemirror/state";
import { Decoration, EditorView, ViewPlugin, highlightActiveLine, keymap, lineNumbers } from "@codemirror/view";
import type { DecorationSet, ViewUpdate } from "@codemirror/view";
import { tags } from "@lezer/highlight";
import { useEffect, useRef } from "react";

export interface EditorProblem {
  from: number;
  to: number;
  message: string;
  severity: "error" | "warning";
}

export interface YamlEditorProps {
  value: string;
  onChange: (text: string) => void;
  onUndo: () => void;
  onRedo: () => void;
  readOnly: boolean;
  label: string;
  problems: EditorProblem[];
  /** moves the cursor and focus; a new `id` makes a new move */
  goTo: { offset: number; id: number } | null;
}

const external = Annotation.define<boolean>();

/** Colors are tokens, so the editor follows the theme with no second palette. */
const highlight = HighlightStyle.define([
  { tag: tags.propertyName, color: "var(--md-sys-color-primary)" },
  { tag: [tags.string, tags.content], color: "var(--md-sys-color-on-surface)" },
  { tag: [tags.number, tags.bool, tags.null, tags.keyword], color: "var(--md-sys-color-tertiary)" },
  { tag: tags.comment, color: "var(--md-sys-color-on-surface-variant)", fontStyle: "italic" },
  { tag: [tags.meta, tags.separator, tags.punctuation, tags.operator], color: "var(--md-sys-color-on-surface-variant)" },
  { tag: [tags.labelName, tags.typeName, tags.special(tags.string)], color: "var(--md-sys-color-secondary)" },
]);

/** A wrapped line continues under its own indent. Classes, not style attributes, so the strict CSP holds. */
const INDENTS = 24;
const indentRules: Record<string, Record<string, string>> = {};
for (let n = 0; n <= INDENTS; n++) indentRules[`.cm-ind-${n}`] = { paddingLeft: `${n + 2}ch`, textIndent: `-${n + 2}ch` };

const wrapIndent = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(view: EditorView) {
      this.decorations = build(view);
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.viewportChanged) this.decorations = build(u.view);
    }
  },
  { decorations: (v) => v.decorations },
);

function build(view: EditorView): DecorationSet {
  const out: Range<Decoration>[] = [];
  for (const { from, to } of view.visibleRanges) {
    for (let pos = from; pos <= to; ) {
      const line = view.state.doc.lineAt(pos);
      const n = Math.min(INDENTS, /^ */.exec(line.text)![0].length);
      out.push(Decoration.line({ class: `cm-ind-${n}` }).range(line.from));
      pos = line.to + 1;
    }
  }
  return Decoration.set(out);
}

const theme = EditorView.theme({
  ...indentRules,
  "&": { backgroundColor: "var(--md-sys-color-surface-container)", color: "var(--md-sys-color-on-surface)", fontSize: "1rem", borderRadius: "var(--md-sys-shape-corner-medium)", border: "1px solid var(--md-sys-color-outline-variant)" },
  "&.cm-focused": { outline: "var(--app-focus-ring-width) solid var(--md-sys-color-secondary)", outlineOffset: "var(--app-focus-ring-offset)" },
  ".cm-scroller": { fontFamily: "var(--app-font-mono)", lineHeight: "1.5", minHeight: "16rem", maxHeight: "min(60dvh, 40rem)" },
  ".cm-content": { caretColor: "var(--md-sys-color-primary)", padding: "0.5rem 0" },
  ".cm-cursor": { borderLeftColor: "var(--md-sys-color-primary)", borderLeftWidth: "2px" },
  ".cm-gutters": { backgroundColor: "var(--md-sys-color-surface-container-high)", color: "var(--md-sys-color-on-surface-variant)", border: "none", borderRadius: "var(--md-sys-shape-corner-medium) 0 0 var(--md-sys-shape-corner-medium)" },
  ".cm-activeLine": { backgroundColor: "color-mix(in srgb, var(--md-sys-color-primary) 8%, transparent)" },
  ".cm-activeLineGutter": { backgroundColor: "transparent", color: "var(--md-sys-color-on-surface)" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground": { backgroundColor: "color-mix(in srgb, var(--md-sys-color-primary) 24%, transparent)" },
  ".cm-diagnostic-error": { borderLeft: "3px solid var(--md-sys-color-error)" },
  ".cm-diagnostic-warning": { borderLeft: "3px solid var(--md-sys-color-tertiary)" },
  ".cm-lintRange-error": { backgroundImage: "none", textDecoration: "underline wavy var(--md-sys-color-error)", textUnderlineOffset: "3px" },
  ".cm-lintRange-warning": { backgroundImage: "none", textDecoration: "underline wavy var(--md-sys-color-tertiary)", textUnderlineOffset: "3px" },
  ".cm-tooltip": { backgroundColor: "var(--md-sys-color-surface-container-high)", color: "var(--md-sys-color-on-surface)", border: "none", borderRadius: "var(--md-sys-shape-corner-small)", boxShadow: "var(--md-sys-elevation-level2)" },
});

function readNonce(): string | undefined {
  const n = document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content;
  return n && !n.startsWith("__") ? n : undefined;
}

/** CodeMirror 6. Loaded on demand. The text lives in the parent; this view only shows and edits it. */
export default function YamlEditor({ value, onChange, onUndo, onRedo, readOnly, label, problems, goTo }: YamlEditorProps) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const cb = useRef({ onChange, onUndo, onRedo });
  useEffect(() => {
    cb.current = { onChange, onUndo, onRedo };
  });

  useEffect(() => {
    if (!host.current) return;
    // Escape then Tab leaves the editor: after Escape the next Tab is not taken for indentation.
    let escaped = false;
    const nonce = readNonce();
    const v = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: value,
        extensions: [
          nonce ? EditorView.cspNonce.of(nonce) : [],
          lineNumbers(),
          highlightActiveLine(),
          yaml(),
          syntaxHighlighting(highlight),
          linter(null),
          lintGutter(),
          theme,
          EditorState.readOnly.of(readOnly),
          EditorView.editable.of(!readOnly),
          EditorView.lineWrapping,
          wrapIndent,
          EditorView.contentAttributes.of({
            "aria-label": label,
            "aria-multiline": "true",
            tabindex: "0",
            autocapitalize: "off",
            autocorrect: "off",
            spellcheck: "false",
            inputmode: "text",
            enterkeyhint: "enter",
          }),
          EditorView.domEventHandlers({
            keydown(e) {
              if (e.key !== "Escape" && e.key !== "Tab") escaped = false;
              return false;
            },
          }),
          keymap.of([
            { key: "Escape", run: () => ((escaped = true), true) },
            { key: "Tab", run: (target) => (escaped ? ((escaped = false), false) : indentMore(target)), shift: (target) => (escaped ? ((escaped = false), false) : indentLess(target)) },
            { key: "Mod-z", run: () => (cb.current.onUndo(), true), preventDefault: true },
            { key: "Mod-y", run: () => (cb.current.onRedo(), true), preventDefault: true },
            { key: "Mod-Shift-z", run: () => (cb.current.onRedo(), true), preventDefault: true },
            ...defaultKeymap.filter((k) => k.key !== "Mod-z" && k.key !== "Mod-y" && k.key !== "Mod-Shift-z" && k.key !== "Escape"),
          ]),
          EditorView.updateListener.of((u) => {
            if (!u.docChanged || u.transactions.some((t) => t.annotation(external))) return;
            cb.current.onChange(u.state.doc.toString());
          }),
        ],
      }),
    });
    view.current = v;
    return () => {
      v.destroy();
      view.current = null;
    };
    // The view is made once per read-only state and label; the text and problems follow in the effects below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [readOnly, label]);

  useEffect(() => {
    const v = view.current;
    if (!v) return;
    const now = v.state.doc.toString();
    if (now === value) return;
    const head = Math.min(v.state.selection.main.head, value.length);
    v.dispatch({ changes: { from: 0, to: now.length, insert: value }, selection: { anchor: head }, annotations: [external.of(true)] });
  }, [value, readOnly, label]);

  useEffect(() => {
    const v = view.current;
    if (!v) return;
    const len = v.state.doc.length;
    const diags: Diagnostic[] = problems.map((p) => ({ from: Math.min(p.from, len), to: Math.min(Math.max(p.to, p.from + 1), len), severity: p.severity, message: p.message }));
    v.dispatch(setDiagnostics(v.state, diags));
  }, [problems, value, readOnly, label]);

  useEffect(() => {
    const v = view.current;
    if (!v || !goTo) return;
    const at = Math.min(goTo.offset, v.state.doc.length);
    v.dispatch({ selection: { anchor: at }, scrollIntoView: true });
    v.focus();
  }, [goTo, readOnly, label]);

  return <div ref={host} className="yaml-editor" />;
}
