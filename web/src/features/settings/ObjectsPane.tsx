import { useState } from "react";
import { useCan, useConfigObjects } from "@/api";
import type { ConfigKind } from "@/api";
import { RailDivider, RailNote } from "@/app/RailLane";
import { RailTile } from "@/ui";
import { knownNamespaces, lowerTitle, objectPath, singular } from "./kinds";
import { CreateDialog } from "./CreateDialog";
import { SlowLoading } from "./SlowLoading";
import { listState } from "./listState";

export function ObjectsPane({ kind, selected }: { kind: ConfigKind; selected: string | undefined }) {
  const q = useConfigObjects(kind.id);
  const state = listState(q);
  const canWrite = useCan("resource_apply") && kind.writable;
  const [creating, setCreating] = useState(false);
  const names = q.data?.map((o) => o.name) ?? [];
  const agents = useConfigObjects(kind.namespaced && !q.data?.length ? "agents" : undefined);
  const namespaces = kind.namespaced ? knownNamespaces(q.data, agents.data) : [];
  return (
    <>
      {canWrite && (
        <>
          <RailTile label="New" aria-label={`New ${lowerTitle(singular(kind))}`} icon="add" onClick={() => setCreating(true)} />
          <RailDivider />
        </>
      )}
      {state === "loading" && <SlowLoading what={kind.title} />}
      {state === "error" && (
        <>
          <RailNote role="alert">The {lowerTitle(kind.title)} did not load.</RailNote>
          <RailTile label="Try again" icon="refresh" onClick={() => void q.refetch()} />
        </>
      )}
      {state === "empty" && <RailNote>No {lowerTitle(kind.title)} yet.</RailNote>}
      {state === "items" &&
        q.data?.map((o) => (
          <RailTile key={`${o.namespace}/${o.name}`} href={objectPath(o.kind, o.namespace, o.name)} label={o.name} selected={selected === `${o.namespace || "-"}/${o.name}`} badge={o.readiness === "not_ready" ? "Not ready" : undefined} />
        ))}
      <CreateDialog open={creating} kind={kind} namespaces={namespaces} namespaced={kind.namespaced} names={names} onClose={() => setCreating(false)} />
    </>
  );
}
