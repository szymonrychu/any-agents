import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { Session } from "@/api";
import { useArchiveSession, usePauseSession, useRenameSession, useResumeSession } from "@/api";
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
  const pause = usePauseSession(session.id);
  const resume = useResumeSession(session.id);
  const [renaming, setRenaming] = useState(false);
  const [title, setTitle] = useState(session.title);
  const [archiving, setArchiving] = useState(false);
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
        <dt>Repository</dt>
        <dd>{session.repository ?? "None"}</dd>
        {session.childCount > 0 && (
          <>
            <dt>Children</dt>
            <dd>
              {plural(session.childCount, "child", "children")}, {session.runningChildren} running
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
        {session.state === "working" && (
          <Button variant="outlined" disabled={!online || pause.isPending} disabledInteractive={!online || pause.isPending} onClick={() => online && pause.mutate()}>
            Pause
          </Button>
        )}
        {session.state === "paused" && (
          <Button variant="outlined" disabled={!online || resume.isPending} disabledInteractive={!online || resume.isPending} onClick={() => online && resume.mutate()}>
            Resume
          </Button>
        )}
        <Button variant="outlined" disabled={!online} disabledInteractive={!online} onClick={() => online && setArchiving(true)}>
          Archive
        </Button>
      </div>
      {!online && <p className="type-body-small">{OFFLINE_REASON} These actions need the server.</p>}
      {(pause.isError || resume.isError) && (
        <p className="type-body-medium" role="alert">
          {(pause.error ?? resume.error)?.message}
        </p>
      )}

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
        <p className="type-body-large">It leaves the list. Its history is kept.</p>
        {archive.isError && (
          <p className="type-body-medium" role="alert">
            {archive.error.message}
          </p>
        )}
      </Dialog>
    </div>
  );
}
