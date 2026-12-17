import { useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useAudit, useCan } from "@/api";
import type { AuditFilter, AuditRecord } from "@/api";
import { LoadProblem } from "@/app/LoadProblem";
import { Page } from "@/app/Page";
import { ago } from "@/features/settings/kinds";
import { PlainName } from "@/features/matrix/PlainName";
import { Button, Select, Skeleton, TextField } from "@/ui";
import { OPERATION_NAMES, describeAudit, operationWords } from "./model";
import "../matrix/rows.css";
import "./queue.css";

export default function Activity() {
  const can = useCan("audit_list");
  const [actor, setActor] = useState("");
  const [operation, setOperation] = useState("");
  const filter: AuditFilter = { ...(actor.trim() ? { actor: actor.trim() } : {}), ...(operation ? { operation } : {}) };
  const key = JSON.stringify(filter);
  return (
    <Page title="Activity" back={{ to: "/settings", label: "Back to settings" }} subtitle="Who did what, newest first">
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
    <ol className="tonal-rows queue__audit" aria-label="Activity">
      {cursors.map((c, i) => (
        <Chunk key={c ?? "first"} filter={filter} cursor={c} last={i === cursors.length - 1} onMore={(next) => setCursors([...cursors, next])} />
      ))}
    </ol>
  );
}

function Chunk({ filter, cursor, last, onMore }: { filter: AuditFilter; cursor: string | undefined; last: boolean; onMore: (cursor: string) => void }) {
  const q = useAudit(filter, cursor);
  if (q.isPending) return <li className="tonal-row queue__audit-row"><Skeleton className="editor-loading__a" /></li>;
  if (q.isError && q.data === undefined) {
    return (
      <li className="tonal-row queue__audit-row">
        <LoadProblem what="The activity did not load" error={q.error} onRetry={() => void q.refetch()} works="The rest of Settings still works." />
      </li>
    );
  }
  return (
    <>
      {q.isError && <li className="tonal-row queue__audit-row type-body-medium load-problem__muted" role="status">This could not be refreshed. It shows the data from {new Date(q.dataUpdatedAt).toLocaleTimeString()}.</li>}
      {q.data.items.length === 0 && cursor === undefined && <li className="tonal-row queue__audit-row type-body-medium queue__empty">Nothing matches.</li>}
      {q.data.items.map((r) => (
        <Row key={r.id} record={r} />
      ))}
      {last && q.data.nextCursor && (
        <li className="tonal-row queue__audit-row">
          <Button variant="tonal" size="medium" onClick={() => onMore(q.data.nextCursor)}>
            Show older
          </Button>
        </li>
      )}
    </>
  );
}

function Row({ record: r }: { record: AuditRecord }) {
  const navigate = useNavigate();
  const s = describeAudit(r);
  return (
    <li className="tonal-row queue__audit-row">
      <p className="type-body-large">
        <PlainName>{r.actor.name}</PlainName> {s.verb}{" "}
        {s.href ? (
          <a
            href={s.href}
            onClick={(e) => {
              e.preventDefault();
              void navigate({ to: s.href as string });
            }}
          >
            {s.what}
          </a>
        ) : (
          s.what
        )}
        .
      </p>
      {s.why && <p className="type-body-medium">{s.why}</p>}
      <p className="type-body-small queue__line">
        <time dateTime={r.at} title={r.at}>
          {ago(r.at)}
        </time>
      </p>
      <details className="queue__detail">
        <summary className="type-label-medium">Details</summary>
        <p className="type-body-small">
          {r.operation} on <code>{r.target}</code>, via {r.actor.via}
          {r.code ? `, ${r.code}` : ""}
        </p>
      </details>
    </li>
  );
}
