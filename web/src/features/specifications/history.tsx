import { useState } from "react";
import { HISTORY_PAGE, useSpecHistory, useSpecs } from "@/api";
import type { SpecEvent } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Isolate, Select } from "@/ui";
import "./specifications.css";

const detailOf = (e: SpecEvent) => Object.entries(e.detail).map(([k, v]) => `${k} ${v}`).join(", ");

export function HistoryList({ spec }: { spec?: string }) {
  const [after, setAfter] = useState(0);
  const query = useSpecHistory({ spec, after });
  return (
    <QueryGate query={query} what="The history did not load">
      {(events) => (
        <div className="spc-panel">
          {events.length === 0 ? (
            <p className="type-body-medium spc-muted">Nothing here.</p>
          ) : (
            <ol className="spc-rows type-body-medium" aria-label="History">
              {events.map((e) => (
                <li key={e.seq}>
                  <span className="spc-muted">{`${e.at}, ${e.actor}, `}</span>
                  <Isolate>{`${e.kind} ${e.entity}`}</Isolate>
                  <span className="spc-muted">{detailOf(e) ? `, ${detailOf(e)}` : ""}</span>
                </li>
              ))}
            </ol>
          )}
          <div className="spc-actions">
            {after > 0 && (
              <Button variant="outlined" onClick={() => setAfter(0)}>
                First page
              </Button>
            )}
            {events.length === HISTORY_PAGE && <Button onClick={() => setAfter(events[events.length - 1]!.seq)}>Next page</Button>}
          </div>
        </div>
      )}
    </QueryGate>
  );
}

export function HistoryPage() {
  const [spec, setSpec] = useState("");
  const specs = useSpecs().data ?? [];
  return (
    <div className="spc-page">
      <div className="spc-filters">
        <Select label="Spec" value={spec} onChange={setSpec} options={[{ value: "", label: "Any spec" }, ...specs.map((s) => ({ value: s.name, label: s.name }))]} />
      </div>
      <HistoryList key={spec} spec={spec || undefined} />
    </div>
  );
}
