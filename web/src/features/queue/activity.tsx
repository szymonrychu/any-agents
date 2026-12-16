import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useAudit, useCan } from "@/api";
import type { AuditFilter, AuditRecord } from "@/api";
import { Page } from "@/app/Page";
import { ago } from "@/features/settings/kinds";
import { PlainName } from "@/features/matrix/PlainName";
import { Banner, Button, Select, Skeleton, TextField } from "@/ui";
import { OPERATION_NAMES, operationWords } from "./model";
import "./queue.css";

export default function Activity() {
  const can = useCan("audit_list");
  const [actor, setActor] = useState("");
  const [operation, setOperation] = useState("");
  const filter: AuditFilter = { ...(actor.trim() ? { actor: actor.trim() } : {}), ...(operation ? { operation } : {}) };
  const key = JSON.stringify(filter);
  return (
    <Page title="Activity" subtitle="Who did what, newest first">
      {!can ? (
        <p className="type-body-medium" role="note">
          You may not read the activity log. <Link to="/settings">Back to settings</Link>
        </p>
      ) : (
        <>
          <div className="queue__filters">
            <TextField label="Person" helper="Their login name or id" value={actor} autoCapitalize="off" spellCheck={false} onChange={(e) => setActor(e.target.value)} />
            <Select label="What was done" value={operation} options={[{ value: "", label: "Anything" }, ...OPERATION_NAMES.map((o) => ({ value: o, label: operationWords(o) }))]} onChange={setOperation} />
          </div>
          <Pages key={key} filter={filter} />
        </>
      )}
    </Page>
  );
}

function Pages({ filter }: { filter: AuditFilter }) {
  const [cursors, setCursors] = useState<(string | undefined)[]>([undefined]);
  return (
    <ol className="queue__audit" aria-label="Activity">
      {cursors.map((c, i) => (
        <Chunk key={c ?? "first"} filter={filter} cursor={c} last={i === cursors.length - 1} onMore={(next) => setCursors([...cursors, next])} />
      ))}
    </ol>
  );
}

function Chunk({ filter, cursor, last, onMore }: { filter: AuditFilter; cursor: string | undefined; last: boolean; onMore: (cursor: string) => void }) {
  const q = useAudit(filter, cursor);
  if (q.isPending) return <li className="queue__audit-row"><Skeleton className="editor-loading__a" /></li>;
  if (q.isError) {
    return (
      <li className="queue__audit-row">
        <Banner tone="error" title="Could not load the activity" actions={<Button variant="text" onClick={() => void q.refetch()}>Try again</Button>}>
          {q.error.message}
        </Banner>
      </li>
    );
  }
  return (
    <>
      {q.data.items.length === 0 && cursor === undefined && <li className="queue__audit-row type-body-medium queue__empty">Nothing matches.</li>}
      {q.data.items.map((r) => (
        <Row key={r.id} record={r} />
      ))}
      {last && q.data.nextCursor && (
        <li className="queue__audit-row">
          <Button variant="tonal" onClick={() => onMore(q.data.nextCursor)}>
            Show older
          </Button>
        </li>
      )}
    </>
  );
}

function Row({ record: r }: { record: AuditRecord }) {
  const bad = r.outcome !== "ok";
  return (
    <li className="queue__audit-row">
      <p className="type-body-large">
        <PlainName>{r.actor.name}</PlainName> {operationWords(r.operation)}
        {bad ? `, but it was ${r.outcome === "refused" ? "refused" : "not done"}${r.code ? ` (${r.code})` : ""}` : ""}.
      </p>
      <p className="type-body-small">
        <time dateTime={r.at} title={r.at}>
          {ago(r.at)}
        </time>
        , via {r.actor.via}, on <code>{r.target}</code>
      </p>
    </li>
  );
}
