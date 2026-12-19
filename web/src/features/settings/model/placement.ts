import { pathText } from "./path";
import type { Path } from "./path";

export type Place = "main" | "more";

const PLACEMENT: Record<string, { main: string[]; more: string[] }> = {
  AgentTemplate: { main: ["spec.skills", "spec.plugins"], more: ["metadata.annotations"] },
  Agent: { main: ["spec.template.inline.skills", "spec.template.inline.plugins"], more: [] },
};

export function placeOf(kind: string | undefined, path: Path): Place | undefined {
  const table = kind ? PLACEMENT[kind] : undefined;
  const text = pathText(path);
  if (table?.main.includes(text)) return "main";
  if (table?.more.includes(text)) return "more";
  return undefined;
}

export const shownByDefault = (kind: string | undefined, path: Path, fallback: boolean): boolean => {
  const place = placeOf(kind, path);
  return place ? place === "main" : fallback;
};

const RANK = { main: 0, undefined: 1, more: 2 } as const;

export function byPlacement<T extends { path: Path }>(kind: string | undefined, fields: readonly T[]): T[] {
  const rank = (f: T) => RANK[String(placeOf(kind, f.path)) as keyof typeof RANK];
  return [...fields].sort((a, b) => rank(a) - rank(b));
}
