import { useEffect, useState } from "react";

type Highlighter = { highlight(text: string, language: string): unknown[] };

let loaded: Highlighter | null = null;
let supportsFn: ((language: string) => boolean) | null = null;
let pending: Promise<void> | null = null;
const waiting = new Set<() => void>();

/** Starts loading refractor once. Until it arrives files show plain text, then colors fade in without moving anything. */
function load(): Promise<void> {
  pending ??= import("./syntax").then((m) => {
    loaded = m.highlighter;
    supportsFn = m.supports;
    waiting.forEach((fn) => fn());
    waiting.clear();
  });
  return pending;
}

/** The highlighter, or null until it has loaded (or when the language is not known). */
export function useHighlighter(language: string | null, enabled: boolean): Highlighter | null {
  const [, tick] = useState(0);
  useEffect(() => {
    if (!enabled || !language || loaded) return;
    const fn = () => tick((n) => n + 1);
    waiting.add(fn);
    void load().catch(() => waiting.delete(fn));
    return () => {
      waiting.delete(fn);
    };
  }, [enabled, language]);
  if (!enabled || !language || !loaded || !supportsFn?.(language)) return null;
  return loaded;
}
