import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useConfigObjects } from "@/api";
import { PaneContext, PaneHeader, usePane } from "@/app/PaneHeader";
import { Button, IconButton, List, ListItem, Skeleton } from "@/ui";
import { AGENTS_ENTRY, entryForSlug, objectPath } from "./kinds";
import type { KindEntry } from "./kinds";
import { CreateDialog } from "./CreateDialog";

/** The objects of the chosen kind, with a back row on top. Agent templates also list the agents. */
export function ObjectsPane({ entry, selected }: { entry: KindEntry; selected: string | undefined }) {
  const navigate = useNavigate();
  const both = entry.slug === "agent-templates" || entry.slug === AGENTS_ENTRY.slug;
  const groups = both ? [entryForSlug("agent-templates")!, AGENTS_ENTRY] : [entry];
  const title = both ? "Agent templates and agents" : entry.title;
  const pane = usePane();
  const back = () => void navigate({ to: "/settings" });
  return (
    <PaneContext value={{ ...pane, onBack: back, backLabel: "Back to Settings" }}>
      <div className="list-pane">
        <PaneHeader title={title} leading={<IconButton icon="arrow_back" label="Back to Settings" onClick={back} />} />
        {groups.map((g) => (
          <Group key={g.slug} entry={g} selected={selected} twoGroups={both} />
        ))}
      </div>
    </PaneContext>
  );
}

function Group({ entry, selected, twoGroups }: { entry: KindEntry; selected: string | undefined; twoGroups: boolean }) {
  const q = useConfigObjects(entry.kind ?? undefined);
  const [creating, setCreating] = useState(false);
  const navigate = useNavigate();
  const names = q.data?.map((o) => o.name) ?? [];
  return (
    <div className="objgroup" role="group" aria-label={entry.title}>
      {twoGroups && <h3 className="type-title-small objgroup__title">{entry.title}</h3>}
      {q.isPending && (
        <div aria-hidden className="objgroup__skeleton">
          <Skeleton className="objgroup__sk" />
          <Skeleton className="objgroup__sk" />
        </div>
      )}
      {q.isError && (
        <div className="objgroup__error">
          <p className="type-body-medium">Could not load the {entry.title.toLowerCase()}. {q.error.message}</p>
          <Button variant="tonal" onClick={() => void q.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {q.data && q.data.length === 0 && <p className="type-body-medium objgroup__empty">No {entry.title.toLowerCase()} yet. Create one to see it here.</p>}
      {q.data && q.data.length > 0 && (
        <List kind="actions" label={entry.title}>
          {q.data.map((o) => (
            <ListItem
              key={o.name}
              href={objectPath(o.kind, o.name)}
              selected={selected === o.name}
              supporting={o.summary}
              trailing={<span className="type-label-small">{!o.managedBy.writable ? "Read only" : o.readiness === "not_ready" ? "Not ready" : ""}</span>}
              onClick={(ev) => {
                ev.preventDefault();
                void navigate({ to: objectPath(o.kind, o.name) });
              }}
            >
              {o.name}
            </ListItem>
          ))}
        </List>
      )}
      <div className="objgroup__new">
        <Button variant="tonal" icon="add" onClick={() => setCreating(true)}>
          New {entry.singular.toLowerCase()}
        </Button>
      </div>
      <CreateDialog open={creating} entry={entry} names={names} onClose={() => setCreating(false)} />
    </div>
  );
}
