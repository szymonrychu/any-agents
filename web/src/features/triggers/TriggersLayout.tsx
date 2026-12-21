import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { createContext, use, useCallback, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { ListDetail } from "@/app/ListDetail";
import { RailDivider, RailNote } from "@/app/RailLane";
import { isBelow } from "@/app/useChildSelected";
import { RailTile, StateShape } from "@/ui";
import { ListSkeleton } from "./States";
import { sortRows } from "./rows";
import type { TriggerRow } from "./rows";
import { useDelayed } from "./useDelayed";
import "./triggers.css";

export interface CreateRequest<I> {
  /** Values to start from, for "Duplicate". */
  initial?: I;
}

interface Actions {
  /** Opens the create dialog, empty or as a copy of an existing one. */
  startCreate: (initial?: unknown) => void;
}

const ActionsContext = createContext<Actions>({ startCreate: () => {} });
export const useTriggerActions = () => use(ActionsContext);

export interface CreateDialogProps<I> {
  initial: I | undefined;
  onClose: () => void;
  onCreated: (id: string) => void;
}

export interface TriggersLayoutProps<R extends TriggerRow, I> {
  /** "/webhooks" */
  base: string;
  title: string;
  /** "webhook" */
  singular: string;
  rows: R[] | undefined;
  isLoading: boolean;
  error: unknown;
  onRetry: () => void;
  /** The one sentence of the empty state. */
  emptyText: string;
  /** Whether the person may create one (their login allows it). */
  canCreate: boolean;
  /** Shown in the detail pane when nothing is selected. */
  placeholder: string;
  renderCreate: (props: CreateDialogProps<I>) => ReactNode;
}

/** The list pane and the detail pane of Webhooks and of Schedules. They differ in their rows and their detail only. */
export function TriggersLayout<R extends TriggerRow, I>({
  base,
  title,
  singular,
  rows,
  isLoading,
  error,
  onRetry,
  emptyText,
  canCreate,
  placeholder,
  renderCreate,
}: TriggersLayoutProps<R, I>) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const selectedId = isBelow(pathname, base) ? decodeURIComponent(pathname.slice(base.length + 1).split("/")[0] ?? "") : null;
  const [create, setCreate] = useState<{ initial: I | undefined } | null>(null);
  const startCreate = useCallback((initial?: unknown) => setCreate({ initial: initial as I | undefined }), []);
  const actions = useMemo(() => ({ startCreate }), [startCreate]);
  const showSkeleton = useDelayed(isLoading && !rows);
  const sorted = useMemo(() => (rows ? sortRows(rows) : []), [rows]);

  const state = !rows && error ? "error" : !rows ? "loading" : rows.length === 0 ? "empty" : "items";

  return (
    <ActionsContext value={actions}>
      <ListDetail
        hasSelection={selectedId !== null}
        backTo={base}
        listLabel={`${title} list`}
        placeholder={<p className="type-body-medium">{state === "empty" ? emptyText : placeholder}</p>}
        detail={<Outlet />}
        list={
          <>
            {canCreate && (
              <>
                <RailTile label="New" aria-label={`New ${singular}`} icon="add" onClick={() => startCreate()} />
                <RailDivider />
              </>
            )}
            {state === "error" && (
              <>
                <RailNote role="alert">The {title.toLowerCase()} did not load.</RailNote>
                <RailTile label="Try again" icon="refresh" onClick={onRetry} />
              </>
            )}
            {state === "empty" && <RailNote>No {title.toLowerCase()} yet.</RailNote>}
            {state === "loading" && (showSkeleton ? <ListSkeleton /> : <RailNote role="status">Loading the {title.toLowerCase()}.</RailNote>)}
            {sorted.map((r) => (
              <RailTile
                key={r.name}
                href={`${base}/${encodeURIComponent(r.name)}`}
                label={r.name}
                leading={<StateShape state={!r.on ? "paused" : (r.last?.shape ?? "queued")} />}
                selected={r.name === selectedId}
                badge={r.project}
              />
            ))}
          </>
        }
      />
      {create &&
        renderCreate({
          initial: create.initial,
          onClose: () => setCreate(null),
          onCreated: (id) => {
            setCreate(null);
            void navigate({ to: `${base}/${encodeURIComponent(id)}` });
          },
        })}
    </ActionsContext>
  );
}
