import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useCan, useConfigObjects } from "@/api";
import type { ConfigKind } from "@/api";
import { PaneContext, PaneHeader, usePane } from "@/app/PaneHeader";
import { LoadProblem } from "@/app/LoadProblem";
import { Button, IconButton, List, ListItem, Select, TextField, Isolate } from "@/ui";
import { SECRETS, knownNamespaces, lowerTitle, objectPath, singular } from "./kinds";
import { CreateDialog } from "./CreateDialog";
import { SlowLoading } from "./SlowLoading";
import { listState } from "./listState";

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
  const namespaces = knownNamespaces(useConfigObjects("agents").data);
  const [picked, setNamespace] = useState("");
  const namespace = picked || namespaces[0] || "";
  const [name, setName] = useState("");
  return (
    <div className="objgroup objgroup__new">
      <p className="type-body-medium">Secrets are never listed. Open one by the name an object refers to. Only its key names show, never a value.</p>
      {namespaces.length > 1 && <Select label="Namespace" value={namespace} options={namespaces.map((n) => ({ value: n, label: n }))} onChange={setNamespace} />}
      {namespaces.length === 0 && <TextField label="Namespace" value={picked} autoCapitalize="off" spellCheck={false} onChange={(e) => setNamespace(e.target.value)} />}
      <TextField label="Name" value={name} autoCapitalize="off" spellCheck={false} onChange={(e) => setName(e.target.value)} />
      <Button variant="tonal" disabled={!name || !namespace} onClick={() => void navigate({ to: objectPath(SECRETS, namespace, name) })}>
        Open
      </Button>
    </div>
  );
}

function Group({ kind, selected }: { kind: ConfigKind; selected: string | undefined }) {
  const q = useConfigObjects(kind.id);
  const state = listState(q);
  const canWrite = useCan("resource_apply") && kind.writable;
  const [creating, setCreating] = useState(false);
  const navigate = useNavigate();
  const names = q.data?.map((o) => o.name) ?? [];
  const agents = useConfigObjects(kind.namespaced && !q.data?.length ? "agents" : undefined);
  const namespaces = kind.namespaced ? knownNamespaces(q.data, agents.data) : [];
  return (
    <div className="objgroup" role="group" aria-label={kind.title}>
      {state === "loading" && <SlowLoading what={kind.title} />}
      {state === "error" && <LoadProblem what={`The ${lowerTitle(kind.title)} did not load`} error={q.error ?? new Error("The request was dropped.")} onRetry={() => void q.refetch()} works="The rest of Settings still works." />}
      {state === "empty" && <p className="type-body-medium objgroup__empty">No {lowerTitle(kind.title)} yet.{canWrite ? " Create one to see it here." : ""}</p>}
      {state === "items" && q.data && (
        <List kind="actions" label={kind.title}>
          {q.data.map((o) => (
            <ListItem
              key={`${o.namespace}/${o.name}`}
              href={objectPath(o.kind, o.namespace, o.name)}
              selected={selected === `${o.namespace || "-"}/${o.name}`}
              supporting={<Isolate>{o.summary}</Isolate>}
              trailing={<span className="type-label-small">{!o.managedBy.writable ? "Read only" : o.readiness === "not_ready" ? "Not ready" : ""}</span>}
              onClick={(ev) => {
                ev.preventDefault();
                void navigate({ to: objectPath(o.kind, o.namespace, o.name) });
              }}
            >
              <Isolate>{o.name}</Isolate>
            </ListItem>
          ))}
        </List>
      )}
      {canWrite && (
        <div className="objgroup__new">
          <Button variant="tonal" icon="add" onClick={() => setCreating(true)}>
            New {lowerTitle(singular(kind))}
          </Button>
        </div>
      )}
      <CreateDialog open={creating} kind={kind} namespaces={namespaces} namespaced={kind.namespaced} names={names} onClose={() => setCreating(false)} />
    </div>
  );
}
