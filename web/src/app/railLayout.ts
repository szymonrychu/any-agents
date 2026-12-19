import { atLeast } from "./breakpoints";
import type { Breakpoint } from "./breakpoints";

export type LevelMode = "full" | "thin" | "detail" | "hidden";

export function railLayout(count: number, bp: Breakpoint): { modes: LevelMode[]; placeholder: boolean } {
  const wide = atLeast(bp, "expanded");
  if (count <= 1) return { modes: count === 1 ? ["full"] : [], placeholder: count === 1 && wide };
  const modes: LevelMode[] = Array.from({ length: count }, (_, i): LevelMode => {
    if (i === count - 1) return "detail";
    if (!wide) return "hidden";
    if (i === 0 && (count === 2 || atLeast(bp, "large"))) return "full";
    return "thin";
  });
  return { modes, placeholder: false };
}
