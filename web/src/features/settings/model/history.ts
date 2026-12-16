/** One undo history over both views. The text is the whole state. */
export interface History {
  past: string[];
  present: string;
  future: string[];
  /** edits with the same key within COALESCE_MS merge into one step (typing in one field) */
  key: string | null;
  at: number;
}

export const COALESCE_MS = 1000;

export const startHistory = (text: string): History => ({ past: [], present: text, future: [], key: null, at: 0 });

export function pushEdit(h: History, text: string, key: string | null = null, now = Date.now()): History {
  if (text === h.present) return h;
  if (key !== null && key === h.key && now - h.at < COALESCE_MS && h.past.length > 0) {
    return { ...h, present: text, future: [], at: now };
  }
  return { past: [...h.past, h.present], present: text, future: [], key, at: now };
}

export function undo(h: History): History {
  const prev = h.past[h.past.length - 1];
  if (prev === undefined) return h;
  return { past: h.past.slice(0, -1), present: prev, future: [h.present, ...h.future], key: null, at: 0 };
}

export function redo(h: History): History {
  const next = h.future[0];
  if (next === undefined) return h;
  return { past: [...h.past, h.present], present: next, future: h.future.slice(1), key: null, at: 0 };
}

export const canUndo = (h: History): boolean => h.past.length > 0;
export const canRedo = (h: History): boolean => h.future.length > 0;
