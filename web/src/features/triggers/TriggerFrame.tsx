import { useNavigate } from "@tanstack/react-router";
import { isApiError } from "@/api";
import { useRef, useState } from "react";
import type { ReactNode } from "react";
import type { ManagedBy } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { Banner, Button, Dialog, IconButton, Menu, MenuItem, StateShape, useSnackbar } from "@/ui";
import { ManagedBox } from "./ManagedBox";

export interface TriggerFrameProps {
  /** "/webhooks" */
  base: string;
  singular: "webhook" | "schedule";
  title: string;
  /** The status line in plain words. */
  status: string;
  /** The shape in front of the status line. */
  shape: string;
  /** When the last delivery or run failed: what it said. */
  lastFailure: string | null;
  managedBy: ManagedBy;
  /** What the person may do, from the operations of their login. */
  canCreate: boolean;
  canDelete: boolean;
  /** "Copy as new" opens the create dialog with this one's spec. */
  onCopy: () => void;
  /** The version on screen when the question was asked; a change meanwhile is a conflict. */
  version: string;
  onDelete: (version: string) => Promise<unknown>;
  /** Says what stops when it is deleted. */
  deleteWhat: ReactNode;
  /** Buttons and switches under the status line. */
  actions: ReactNode;
  children: ReactNode;
}

/** What Webhooks and Schedules share in the detail pane: header and more menu, status line, actions, read only note, delete. */
export function TriggerFrame({ base, singular, title, status, shape, lastFailure, managedBy, canCreate, canDelete, onCopy, version, onDelete, deleteWhat, actions, children }: TriggerFrameProps) {
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const [deleting, setDeleting] = useState<"ask" | "busy" | null>(null);
  const asked = useRef(version);
  const writable = managedBy.writable;

  const doDelete = async () => {
    setDeleting("busy");
    try {
      await onDelete(asked.current);
      snackbar.show({ message: "Deleted" });
      void navigate({ to: base });
    } catch (e) {
      setDeleting(null);
      snackbar.show({ message: isApiError(e) && e.code === "conflict" ? `It changed meanwhile, so it was not deleted. Open it again to see the new version.` : `Could not delete it. ${e instanceof Error ? e.message : ""}` });
    }
  };

  return (
    <>
      <PaneHeader
        title={title}
        actions={
          (canCreate || (canDelete && writable)) && (
            <Menu trigger={<IconButton icon="more_vert" label="More actions" />}>
              {canCreate && (
                <MenuItem icon="content_copy" onSelect={onCopy}>
                  Copy as new
                </MenuItem>
              )}
              {canDelete && writable && (
                <MenuItem icon="delete" onSelect={() => {
                    asked.current = version;
                    setDeleting("ask");
                  }}>
                  Delete
                </MenuItem>
              )}
            </Menu>
          )
        }
      />
      <div className="trg-detail">
        <p className="trg-status type-title-medium" data-testid="status-line">
          <StateShape state={shape} decorative />
          <span>{status}</span>
        </p>
        <ManagedBox singular={singular} managedBy={managedBy} onCopyAsNew={onCopy} canCreate={canCreate} />
        {lastFailure && (
          <Banner tone="error" className="trg-banner" title={singular === "webhook" ? "The last delivery failed" : "The last run failed"}>
            {lastFailure}
          </Banner>
        )}
        <div className="trg-actions">{actions}</div>
        {children}
      </div>
      <Dialog
        open={deleting !== null}
        alert
        title={`Delete ${title}?`}
        onClose={() => setDeleting(null)}
        actions={
          <>
            <Button variant="text" onClick={() => setDeleting(null)} disabled={deleting === "busy"}>
              Cancel
            </Button>
            <Button variant="filled" onClick={() => void doDelete()} disabled={deleting === "busy"}>
              {`Delete ${singular}`}
            </Button>
          </>
        }
      >
        <div className="type-body-medium">{deleteWhat}</div>
      </Dialog>
    </>
  );
}
