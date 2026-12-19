import { useState } from "react";
import { SKILLS_HISTORY_PAGE, useSkillsHistory } from "@/api";
import type { SkillEvent } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Isolate } from "@/ui";
import "./skills.css";

export function EventList({ events }: { events: SkillEvent[] }) {
  return events.length === 0 ? (
    <p className="type-body-medium skl-muted">Nothing here.</p>
  ) : (
    <ol className="skl-rows type-body-medium" aria-label="History">
      {events.map((e) => (
        <li key={e.seq}>
          <span className="skl-muted">{`${e.at}, ${e.by}, ${e.what} `}</span>
          {e.skill && <Isolate>{e.skill}</Isolate>}
          <span className="skl-muted">{e.detail ? `, ${e.detail}` : ""}</span>
        </li>
      ))}
    </ol>
  );
}

export function HistoryPage() {
  const [before, setBefore] = useState(0);
  const query = useSkillsHistory(before);
  return (
    <QueryGate query={query} what="The history did not load">
      {(events) => (
        <div className="skl-panel skl-pad">
          <EventList events={events} />
          <div className="skl-actions">
            {before > 0 && (
              <Button variant="outlined" onClick={() => setBefore(0)}>
                Newest
              </Button>
            )}
            {events.length === SKILLS_HISTORY_PAGE && <Button onClick={() => setBefore(events[events.length - 1]!.seq)}>Older</Button>}
          </div>
        </div>
      )}
    </QueryGate>
  );
}
