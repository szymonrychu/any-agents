import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { createContext, use, useCallback, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { ListDetail } from "@/app/ListDetail";
import { PaneHeader } from "@/app/PaneHeader";
import { isBelow } from "@/app/useChildSelected";
import { Button, List, ListItem, StateShape, Isolate } from "@/ui";
import { EmptyState, ErrorState, ListSkeleton } from "./States";
import { rowText, sortRows } from "./rows";
import type { TriggerRow } from "./rows";
import { useDelayed } from "./useDelayed";
import { useNow } from "./useNow";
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
  const now = useNow();
  const selectedId = isBelow(pathname, base) ? decodeURIComponent(pathname.slice(base.length + 1).split("/")[0] ?? "") : null;
  const [create, setCreate] = useState<{ initial: I | undefined } | null>(null);
  const startCreate = useCallback((initial?: unknown) => setCreate({ initial: initial as I | undefined }), []);
  const actions = useMemo(() => ({ startCreate }), [startCreate]);
  const showSkeleton = useDelayed(isLoading && !rows);
  const sorted = useMemo(() => (rows ? sortRows(rows) : []), [rows]);

  const newButton = !canCreate ? undefined : (
    <Button variant="tonal" icon="add" aria-label={`New ${singular}`} onClick={() => startCreate()}>
      New
    </Button>
  );
  const empty = !!rows && rows.length === 0;

  return (
    <ActionsContext value={actions}>
      <ListDetail
        hasSelection={selectedId !== null}
        backTo={base}
        listLabel={`${title} list`}
        placeholder={<p className="type-body-medium">{placeholder}</p>}
        detail={<Outlet />}
        list={
          <div className="list-pane trg-list">
            <PaneHeader title={title} actions={rows && !empty ? newButton : undefined} />
            {error && !rows ? (
              <ErrorState what={`The ${title.toLowerCase()} did not load`} error={error} onRetry={onRetry} />
            ) : empty ? (
              <EmptyState
                title={`No ${title.toLowerCase()} yet`}
                action={
                  canCreate ? (
                    <Button variant="filled" icon="add" onClick={() => startCreate()}>
                      {`New ${singular}`}
                    </Button>
                  ) : undefined
                }
              >
                {emptyText}
              </EmptyState>
            ) : !rows ? (
              showSkeleton ? <ListSkeleton /> : <p className="visually-hidden">Loading the {title.toLowerCase()}.</p>
            ) : (
              <List kind="actions" label={title}>
                {sorted.map((r) => {
                                    const to = `${base}/${encodeURIComponent(r.name)}`;
                  return (
                    <ListItem
                      key={r.name}
                      href={to}
                      selected={r.name === selectedId}
                      leading={<StateShape state={!r.on ? "paused" : (r.last?.shape ?? "queued")} decorative />}
                      supporting={rowText(r, now)}
                      onClick={(e) => {
                        e.preventDefault();
                        void navigate({ to });
                      }}
                      data-testid="trigger-row"
                    >
                      <Isolate>{r.name}</Isolate>
                    </ListItem>
                  );
                })}
              </List>
            )}
          </div>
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
