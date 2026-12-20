import { useMemo } from "react";
import type { Session } from "@/api";
import { StateShape, Tabs } from "@/ui";
import { shapeState, stateWord } from "./lib/format";

export function ActiveTabs({ sessions, selectedId, onSelect }: { sessions: readonly Session[]; selectedId: string | null; onSelect: (id: string) => void }) {
  const tabs = useMemo(
    () =>
      sessions.map((s) => ({
        value: s.id,
        label: (
          <span className="active-tab">
            <StateShape state={shapeState(s.state)} size={20} decorative />
            <span className="active-tab__title">
              <span className="visually-hidden">{stateWord(s.state)}. </span>
              {s.title}
            </span>
          </span>
        ),
      })),
    [sessions],
  );
  if (sessions.length === 0) return null;
  return (
    <div className="active-tabs">
      <Tabs variant="secondary" label="Active agents" idPrefix="agent" tabs={tabs} value={selectedId ?? ""} onChange={onSelect} />
    </div>
  );
}
