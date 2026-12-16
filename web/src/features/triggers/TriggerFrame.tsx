import { useBlocker, useNavigate } from "@tanstack/react-router";
import { useRef, useState } from "react";
import type { ReactNode } from "react";
import { isApiError } from "@/api";
import type { Actor, TriggerRun } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { Banner, Button, Dialog, IconButton, Menu, MenuItem, StateShape, Switch, useSnackbar } from "@/ui";
import { ChangeBar } from "./ChangeBar";
import { changedText } from "./format";
import type { Editable } from "./useEditable";
import { useNow } from "./useNow";

export interface TriggerFrameProps<F extends object> {
  /** "/webhooks" */
  base: string;
  singular: "webhook" | "schedule";
  /** The saved name, shown as the title. */
  title: string;
  /** The status line in plain words. */
  status: string;
  /** The shape in front of the status line. */
  shape: string;
  /** When the last run failed: what it said. */
  lastFailure: string | null;
  enabled: boolean;
  onToggle: (on: boolean) => Promise<unknown>;
  onRunNow: () => Promise<TriggerRun>;
  onDuplicate: () => void;
  onDelete: () => Promise<unknown>;
  /** Says what stops when it is deleted. */
  deleteWhat: ReactNode;
  editable: Editable<F>;
  /** Who changed the server's copy last, for the banner when it moved under the edits. */
  theirsChangedBy: Actor | undefined;
  /** Saves the edits against `editable.baseVersion`. Rejects with the ApiError. */
  save: () => Promise<unknown>;
  /** A 409 gave us what the server has now. */
  onConflict: (current: unknown) => void;
  /** Why saving is off, for the field that is wrong. */
  blockedReason: string | undefined;
  children: ReactNode;
}

/**
 * What Webhooks and Schedules share in the detail pane: header and more menu, status line, actions, the banner
 * for a change from outside, the bar at the bottom with Discard and Save, and the questions asked once (leave, delete).
 */
export function TriggerFrame<F extends object>({
  base,
  singular,
  title,
  status,
  shape,
  lastFailure,
  enabled,
  onToggle,
  onRunNow,
  onDuplicate,
  onDelete,
  deleteWhat,
  editable,
  theirsChangedBy,
  save,
  onConflict,
  blockedReason,
  children,
}: TriggerFrameProps<F>) {
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const now = useNow();
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [toggling, setToggling] = useState<boolean | null>(null);
  const [running, setRunning] = useState(false);
  const [deleting, setDeleting] = useState<"ask" | "busy" | null>(null);
  const leaving = useRef(false);

  const blocker = useBlocker({
    shouldBlockFn: () => editable.dirty && !leaving.current,
    enableBeforeUnload: () => editable.dirty,
    withResolver: true,
  });

  const message = (e: unknown) => (e instanceof Error ? e.message : "Something went wrong.");

  const doSave = async () => {
    setSaving(true);
    setSaveError(null);
    try {
      await save();
      editable.discard();
      snackbar.show({ message: "Saved" });
    } catch (e) {
      if (isApiError(e) && e.code === "conflict") onConflict(e.current);
      else setSaveError(`${message(e)} Your changes are still here.`);
    } finally {
      setSaving(false);
    }
  };

  const toggle = async (on: boolean) => {
    setToggling(on);
    try {
      await onToggle(on);
      snackbar.show({ message: on ? "Turned on" : "Turned off" });
    } catch (e) {
      snackbar.show({ message: `Could not turn it ${on ? "on" : "off"}. ${message(e)}` });
    } finally {
      setToggling(null);
    }
  };

  const runNow = async () => {
    setRunning(true);
    try {
      const run = await onRunNow();
      snackbar.show({
        message: "Run started",
        action: run.sessionId ? { label: "Open session", onClick: () => void navigate({ to: `/agents/${run.sessionId}` }) } : undefined,
      });
    } catch (e) {
      snackbar.show({ message: `Could not start a run. ${message(e)}` });
    } finally {
      setRunning(false);
    }
  };

  const doDelete = async () => {
    setDeleting("busy");
    try {
      await onDelete();
      leaving.current = true;
      snackbar.show({ message: "Deleted" });
      void navigate({ to: base });
    } catch (e) {
      setDeleting(null);
      snackbar.show({ message: `Could not delete it. ${message(e)}` });
    }
  };

  const shownEnabled = toggling ?? enabled;
  const stale = editable.stale;
  const n = editable.changed.length;

  return (
    <>
      <PaneHeader
        title={title}
        actions={
          <Menu trigger={<IconButton icon="more_vert" label="More actions" />}>
            <MenuItem icon="content_copy" onSelect={onDuplicate}>
              Duplicate
            </MenuItem>
            <MenuItem icon="delete" onSelect={() => setDeleting("ask")}>
              Delete
            </MenuItem>
          </Menu>
        }
      />
      <div className="trg-detail" data-dirty={editable.dirty ? "" : undefined}>
        <p className="trg-status type-title-medium" data-testid="status-line">
          <StateShape state={enabled ? shape : "paused"} decorative />
          <span>{status}</span>
        </p>

        {lastFailure && (
          <Banner tone="error" className="trg-banner" title="The last run failed">
            {lastFailure}
          </Banner>
        )}

        {stale && (
          <Banner
            tone="warning"
            className="trg-banner"
            title={theirsChangedBy ? changedText(theirsChangedBy, now) : `This ${singular} was changed somewhere else`}
            actions={
              <>
                <Button variant="text" onClick={editable.takeTheirs}>
                  Use theirs
                </Button>
                <Button variant="text" onClick={editable.keepMine}>
                  Keep mine
                </Button>
              </>
            }
          >
            Your changes are still here. Use theirs drops them. Keep mine saves them over the new version.
          </Banner>
        )}

        {saveError && (
          <Banner tone="error" className="trg-banner" title="Could not save">
            {saveError}
          </Banner>
        )}

        <div className="trg-actions">
          <Button variant="tonal" icon="play_arrow" onClick={() => void runNow()} disabled={running}>
            Run now
          </Button>
          <Switch label="Enabled" checked={shownEnabled} disabled={toggling !== null} onChange={(on) => void toggle(on)} />
        </div>

        {children}
      </div>

      {editable.dirty && (
        <ChangeBar
          count={n}
          saving={saving}
          onDiscard={() => {
            editable.discard();
            setSaveError(null);
          }}
          onSave={() => void doSave()}
          blockedReason={stale ? "Choose Use theirs or Keep mine first." : blockedReason}
        />
      )}

      <Dialog
        open={blocker.status === "blocked"}
        alert
        title="Leave without saving?"
        onClose={() => blocker.reset?.()}
        actions={
          <>
            <Button variant="text" onClick={() => blocker.reset?.()}>
              Keep editing
            </Button>
            <Button variant="filled" onClick={() => blocker.proceed?.()}>
              Leave
            </Button>
          </>
        }
      >
        <p className="type-body-large">
          You have {n} unsaved {n === 1 ? "change" : "changes"} to {title}. Leaving drops them.
        </p>
      </Dialog>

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
        <div className="type-body-large">{deleteWhat}</div>
      </Dialog>
    </>
  );
}
