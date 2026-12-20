import { atLeast } from "./breakpoints";
import type { Breakpoint } from "./breakpoints";

export type LevelKind = "lane" | "list" | "detail";
export type LevelMode = "lane" | "list" | "detail" | "hidden";

export interface RailLayout {
  modes: LevelMode[];
  mainRail: boolean;
  placeholder: boolean;
}

/** The main rail is a lane too: it shows when the route has no feature lane, or when every lane is expanded. */
export function mainRailShown(laneCount: number, bp: Breakpoint, expanded: boolean): boolean {
  return atLeast(bp, "medium") && (laneCount === 0 || expanded);
}

/** Collapsed shows the innermost lane and the detail, expanded every lane. Lists keep their own pane from 840 px. */
export function railLayout(kinds: LevelKind[], bp: Breakpoint, expanded: boolean): RailLayout {
  const lanes = atLeast(bp, "medium");
  const two = atLeast(bp, "expanded");
  const laneCount = kinds.filter((k) => k === "lane").length;
  const innermost = kinds.lastIndexOf("lane");
  const hasDetail = kinds.includes("detail");
  const modes = kinds.map((k, i): LevelMode => {
    if (k === "detail") return "detail";
    if (k === "list") return two || !hasDetail ? "list" : "hidden";
    if (lanes) return expanded || i === innermost ? "lane" : "hidden";
    return i === innermost && !hasDetail ? "lane" : "hidden";
  });
  return {
    modes,
    mainRail: mainRailShown(laneCount, bp, expanded),
    placeholder: kinds.length > 0 && !hasDetail && (laneCount > 0 ? lanes : two),
  };
}
