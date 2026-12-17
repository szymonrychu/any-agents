import type { UsedBy } from "@/api";
import { Button, Dialog, Isolate } from "@/ui";
import { useKindLabel } from "./parts";
import { lowerTitle } from "./kinds";

export function LeaveDialog({ open, onKeep, onLeave }: { open: boolean; onKeep: () => void; onLeave: () => void }) {
  return (
    <Dialog
      open={open}
      alert
      onClose={onKeep}
      title="Leave without saving?"
      actions={
        <>
          <Button variant="text" onClick={onKeep}>
            Keep editing
          </Button>
          <Button variant="text" onClick={onLeave}>
            Leave
          </Button>
        </>
      }
    >
      <p className="type-body-medium">Your changes are not saved. If you leave, they are lost.</p>
    </Dialog>
  );
}

export function DeleteDialog({ open, name, usedBy, busy, error, onCancel, onDelete }: { open: boolean; name: string; usedBy: UsedBy[]; busy: boolean; error?: string; onCancel: () => void; onDelete: () => void }) {
  const label = useKindLabel();
  return (
    <Dialog
      open={open}
      alert
      onClose={onCancel}
      title={`Delete ${name}?`}
      actions={
        <>
          <Button variant="text" onClick={onCancel}>
            Cancel
          </Button>
          <Button variant="text" disabled={busy} onClick={onDelete}>
            Delete
          </Button>
        </>
      }
    >
      {usedBy.length === 0 ? (
        <p className="type-body-medium">Nothing uses it. This cannot be undone.</p>
      ) : (
        <>
          <p className="type-body-medium">These use it and will stop working until they point somewhere else:</p>
          <ul className="type-body-medium">
            {usedBy.map((u) => (
              <li key={`${u.kind}/${u.name}`}>
                <Isolate>{u.name}</Isolate> ({lowerTitle(label(u.kind))})
              </li>
            ))}
          </ul>
          <p className="type-body-medium">This cannot be undone.</p>
        </>
      )}
      {error && <p className="field__error type-body-medium">{error}</p>}
    </Dialog>
  );
}
