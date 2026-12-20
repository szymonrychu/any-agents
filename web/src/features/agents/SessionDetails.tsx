import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { Session } from "@/api";
import { isRunId, runningChildrenOf, useArchiveSession, useCan, useDeleteSession, useRenameSession, useSessions } from "@/api";
import { Button, Dialog, IconButton, TextField, useSnackbar } from "@/ui";
import { OFFLINE_REASON, useOnline } from "./Connection";
import { ago, plural, startedByText, stateWord } from "./lib/format";

function CopyId({ label, value }: { label: string; value: string }) {
  const snackbar = useSnackbar();
  return (
    <div className="details__id">
      <code className="type-body-small">{value}</code>
      <IconButton
        icon="content_copy"
        label={`Copy ${label}`}
        onClick={() => {
          navigator.clipboard.writeText(value).then(
            () => snackbar.show({ message: `Copied ${label}` }),
            () => snackbar.show({ message: "Copy did not work in this browser" }),
          );
        }}
      />
    </div>
  );
}

/** Who and when, where, the ids, and the things you can do to the agent itself. */
export function DetailsPanel({ session, now }: { session: Session; now: number }) {
  const online = useOnline();
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const rename = useRenameSession(session.id);
  const archive = useArchiveSession(session.id);
  const [renaming, setRenaming] = useState(false);
  const [title, setTitle] = useState(session.title);
  const [archiving, setArchiving] = useState(false);
  const all = useSessions();
  const running = runningChildrenOf(all.data ?? [], session.id);
  const canDelete = useCan("session_delete") && !isRunId(session.id);
  const del = useDeleteSession(session.id);
  const [deleting, setDeleting] = useState(false);
  const d = (t: string) => new Date(t).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });

  return (
    <div className="details">
      <dl className="details__list type-body-medium">
        <dt>Title</dt>
        <dd>{session.title}</dd>
        <dt>Agent</dt>
        <dd>{session.agent}</dd>
        <dt>State</dt>
        <dd>{stateWord(session.state)}</dd>
        <dt>Started by</dt>
        <dd>{startedByText(session.startedBy)}</dd>
        <dt>Started</dt>
        <dd>
          {d(session.createdAt)}, {ago(session.createdAt, now)}
        </dd>
        <dt>Last change</dt>
        <dd>{ago(session.updatedAt, now)}</dd>
        <dt>Project</dt>
        <dd>{session.project ?? "None"}</dd>
        {session.childCount > 0 && (
          <>
            <dt>Children</dt>
            <dd>
              {plural(session.childCount, "child", "children")}, {running} running
            </dd>
          </>
        )}
        {session.rooms && session.rooms.length > 0 && (
          <>
            <dt>Rooms</dt>
            <dd>
              <ul className="details__helpers">
                {session.rooms.map((r) => (
                  <li key={r.name}>
                    <Link to="/messages/$channel" params={{ channel: r.name }}>
                      {r.name}
                    </Link>
                    , {r.role}, {r.state}
                  </li>
                ))}
              </ul>
            </dd>
          </>
        )}
        {session.subagents.length > 0 && (
          <>
            <dt>Helpers</dt>
            <dd>
              <ul className="details__helpers">
                {session.subagents.map((h) => (
                  <li key={h.id}>
                    {h.name}, {h.running ? "working" : "done"}
                  </li>
                ))}
              </ul>
            </dd>
          </>
        )}
        <dt>Session id</dt>
        <dd>
          <CopyId label="session id" value={session.id} />
        </dd>
        {session.parentId && (
          <>
            <dt>Parent id</dt>
            <dd>
              <CopyId label="parent id" value={session.parentId} />
            </dd>
          </>
        )}
      </dl>

      <div className="details__actions">
        <Button variant="outlined" disabled={!online} disabledInteractive={!online} onClick={() => online && (setTitle(session.title), setRenaming(true))}>
          Rename
        </Button>
        <Button variant="outlined" disabled={!online} disabledInteractive={!online} onClick={() => online && setArchiving(true)}>
          Archive
        </Button>
        {canDelete && (
          <Button variant="outlined" disabled={!online} disabledInteractive={!online} onClick={() => online && setDeleting(true)}>
            Delete
          </Button>
        )}
      </div>
      {!online && <p className="type-body-small">{OFFLINE_REASON} These actions need the server.</p>}

      <Dialog
        open={renaming}
        onClose={() => setRenaming(false)}
        title="Rename"
        actions={
          <>
            <Button variant="text" onClick={() => setRenaming(false)}>
              Cancel
            </Button>
            <Button
              variant="filled"
              disabled={rename.isPending || title.trim() === ""}
              onClick={() =>
                rename.mutate(title, {
                  onSuccess: () => {
                    setRenaming(false);
                    snackbar.show({ message: "Renamed" });
                  },
                })
              }
            >
              Rename
            </Button>
          </>
        }
      >
        <TextField label="Title" value={title} onChange={(e) => setTitle(e.target.value)} />
        {rename.isError && (
          <p className="type-body-medium" role="alert">
            {rename.error.message}
          </p>
        )}
      </Dialog>

      <Dialog
        open={deleting}
        alert
        onClose={() => setDeleting(false)}
        title="Delete this agent?"
        actions={
          <>
            <Button variant="text" onClick={() => setDeleting(false)}>
              Keep it
            </Button>
            <Button
              variant="filled"
              disabled={del.isPending}
              onClick={() =>
                del.mutate(
                  { force: running > 0 },
                  {
                    onSuccess: () => {
                      setDeleting(false);
                      snackbar.show({ message: "Deleted" });
                      void navigate({ to: "/agents" });
                    },
                  },
                )
              }
            >
              Delete
            </Button>
          </>
        }
      >
        <p className="type-body-medium">{running > 0 ? `${plural(running, "child", "children")} still running will be stopped. ` : ""}The session and its history are removed. This cannot be undone.</p>
        {del.isError && (
          <p className="type-body-medium" role="alert">
            {del.error.message}
          </p>
        )}
      </Dialog>

      <Dialog
        open={archiving}
        onClose={() => setArchiving(false)}
        title="Archive this agent?"
        actions={
          <>
            <Button variant="text" onClick={() => setArchiving(false)}>
              Keep it
            </Button>
            <Button
              variant="filled"
              disabled={archive.isPending}
              onClick={() =>
                archive.mutate(undefined, {
                  onSuccess: () => {
                    setArchiving(false);
                    snackbar.show({ message: "Archived" });
                    void navigate({ to: "/agents" });
                  },
                })
              }
            >
              Archive
            </Button>
          </>
        }
      >
        <p className="type-body-medium">It leaves the list. Its history is kept.</p>
        {archive.isError && (
          <p className="type-body-medium" role="alert">
            {archive.error.message}
          </p>
        )}
      </Dialog>
    </div>
  );
}
