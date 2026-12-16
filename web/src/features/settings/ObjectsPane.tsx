import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useCan, useConfigObjects } from "@/api";
import type { ConfigKind } from "@/api";
import { PaneContext, PaneHeader, usePane } from "@/app/PaneHeader";
import { Button, IconButton, List, ListItem, Skeleton, TextField } from "@/ui";
import { SECRETS, objectPath, singular } from "./kinds";
import { CreateDialog } from "./CreateDialog";

/** The objects of the chosen kind, with a back row on top. */
export function ObjectsPane({ kind, selected }: { kind: ConfigKind; selected: string | undefined }) {
  const navigate = useNavigate();
  const pane = usePane();
  const back = () => void navigate({ to: "/settings" });
  return (
    <PaneContext value={{ ...pane, onBack: back, backLabel: "Back to Settings" }}>
      <div className="list-pane">
        <PaneHeader title={kind.title} leading={<IconButton icon="arrow_back" label="Back to Settings" onClick={back} />} />
        {kind.id === SECRETS ? <SecretsGroup /> : <Group kind={kind} selected={selected} />}
      </div>
    </PaneContext>
  );
}

/** Secrets are never listed: one opens by the name an object refers to. */
function SecretsGroup() {
  const navigate = useNavigate();
  const [namespace, setNamespace] = useState("kagent");
  const [name, setName] = useState("");
  return (
    <div className="objgroup objgroup__new">
      <p className="type-body-medium">Secrets are never listed. Open one by the name an object refers to. Only its key names show, never a value.</p>
      <TextField label="Namespace" value={namespace} autoCapitalize="off" spellCheck={false} onChange={(e) => setNamespace(e.target.value)} />
      <TextField label="Name" value={name} autoCapitalize="off" spellCheck={false} onChange={(e) => setName(e.target.value)} />
      <Button variant="tonal" disabled={!name || !namespace} onClick={() => void navigate({ to: objectPath(SECRETS, namespace, name) })}>
        Open
      </Button>
    </div>
  );
}

function Group({ kind, selected }: { kind: ConfigKind; selected: string | undefined }) {
  const q = useConfigObjects(kind.id);
  const canWrite = useCan("resource_apply") && kind.writable;
  const [creating, setCreating] = useState(false);
  const navigate = useNavigate();
  const names = q.data?.map((o) => o.name) ?? [];
  const namespace = kind.namespaced ? (q.data?.[0]?.namespace ?? "kagent") : "";
  return (
    <div className="objgroup" role="group" aria-label={kind.title}>
      {q.isPending && (
        <div aria-hidden className="objgroup__skeleton">
          <Skeleton className="objgroup__sk" />
          <Skeleton className="objgroup__sk" />
        </div>
      )}
      {q.isError && (
        <div className="objgroup__error">
          <p className="type-body-medium">Could not load the {kind.title.toLowerCase()}. {q.error.message}</p>
          <Button variant="tonal" onClick={() => void q.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {q.data && q.data.length === 0 && <p className="type-body-medium objgroup__empty">No {kind.title.toLowerCase()} yet.{canWrite ? " Create one to see it here." : ""}</p>}
      {q.data && q.data.length > 0 && (
        <List kind="actions" label={kind.title}>
          {q.data.map((o) => (
            <ListItem
              key={`${o.namespace}/${o.name}`}
              href={objectPath(o.kind, o.namespace, o.name)}
              selected={selected === `${o.namespace || "-"}/${o.name}`}
              supporting={o.summary}
              trailing={<span className="type-label-small">{!o.managedBy.writable ? "Read only" : o.readiness === "not_ready" ? "Not ready" : ""}</span>}
              onClick={(ev) => {
                ev.preventDefault();
                void navigate({ to: objectPath(o.kind, o.namespace, o.name) });
              }}
            >
              {o.name}
            </ListItem>
          ))}
        </List>
      )}
      {canWrite && (
        <div className="objgroup__new">
          <Button variant="tonal" icon="add" onClick={() => setCreating(true)}>
            New {singular(kind).toLowerCase()}
          </Button>
        </div>
      )}
      <CreateDialog open={creating} kind={kind} namespace={namespace} names={names} onClose={() => setCreating(false)} />
    </div>
  );
}
