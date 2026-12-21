import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { Session } from "@/api";
import { isRunId, runningChildrenOf, useArchiveSession, useCan, useChangeSet, useDeleteSession, useRenameSession, useSessions } from "@/api";
import { Button, Dialog, IconButton, Menu, MenuItem, TextField, useSnackbar } from "@/ui";
import { useOnline } from "./Connection";
import { plural } from "./lib/format";

export function SessionMenu({ session }: { session: Session }) {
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
  const changeSet = useChangeSet(session.id).data;
  const hasChanges = (changeSet?.files.length ?? 0) > 0;

  return (
    <>
      <Menu trigger={<IconButton icon="more_vert" label="More" />}>
        <MenuItem disabled={!online} onSelect={() => (setTitle(session.title), setRenaming(true))}>
          Rename
        </MenuItem>
        <MenuItem disabled={!online} onSelect={() => setArchiving(true)}>
          Archive
        </MenuItem>
        {canDelete && (
          <MenuItem disabled={!online} onSelect={() => setDeleting(true)}>
            Delete
          </MenuItem>
        )}
        <MenuItem
          onSelect={() => {
            navigator.clipboard.writeText(session.id).then(
              () => snackbar.show({ message: "Copied session id" }),
              () => snackbar.show({ message: "Copy did not work in this browser" }),
            );
          }}
        >
          Copy session id
        </MenuItem>
        {hasChanges && changeSet && (
          <MenuItem onSelect={() => void navigate({ to: "/agents/$sessionId/review", params: { sessionId: session.id }, search: { change: changeSet.id } })}>Review changes</MenuItem>
        )}
      </Menu>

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

    </>
  );
}
