import { useReducer } from "react";
import { pushEdit, redo, startHistory, undo } from "./model/history";
import type { History } from "./model/history";

export interface EditorState {
  history: History;
  /** the text as stored on the server at `baseRv`, or what a new object starts from */
  base: string;
  baseRv: string;
}

export type EditorAction =
  | { type: "edit"; fn: (text: string) => string; key?: string }
  | { type: "set"; text: string; key?: string }
  | { type: "undo" }
  | { type: "redo" }
  | { type: "discard" }
  /** the stored object changed or was saved: this is the new base, and edits start from it */
  | { type: "adopt"; yaml: string; rv: string; keepText?: string };

export const textOf = (s: EditorState): string => s.history.present;

export function reducer(s: EditorState, a: EditorAction): EditorState {
  switch (a.type) {
    case "edit":
      return { ...s, history: pushEdit(s.history, a.fn(s.history.present), a.key ?? null) };
    case "set":
      return { ...s, history: pushEdit(s.history, a.text, a.key ?? null) };
    case "undo":
      return { ...s, history: undo(s.history) };
    case "redo":
      return { ...s, history: redo(s.history) };
    case "discard":
      return { ...s, history: pushEdit(s.history, s.base) };
    case "adopt": {
      const h = startHistory(a.yaml);
      return { base: a.yaml, baseRv: a.rv, history: a.keepText !== undefined ? pushEdit(h, a.keepText) : h };
    }
  }
}

export function useEditorState(base: string, rv: string) {
  return useReducer(reducer, undefined, (): EditorState => ({ history: startHistory(base), base, baseRv: rv }));
}
