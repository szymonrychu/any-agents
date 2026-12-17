import type { ManagedBy } from "@/api";
import { Button, Isolate } from "@/ui";

export interface ManagedBoxProps {
  singular: "webhook" | "schedule";
  managedBy: ManagedBy;
  onCopyAsNew: () => void;
  canCreate: boolean;
}

/** Said at the top of a read only object: where it lives, a link to the file, and the way to an editable copy. */
export function ManagedBox({ singular, managedBy: m, onCopyAsNew, canCreate }: ManagedBoxProps) {
  if (m.writable) return null;
  return (
    <div className="managed-box" role="note" data-testid="managed-box">
      <p className="type-title-small managed-box__title">Read only</p>
      <p className="type-body-medium managed-box__text">
        {m.reason ? <Isolate>{m.reason}</Isolate> : `${m.source === "helm" ? "Installed by Helm" : "Kept in git"}. Change it there, or copy it to a new ${singular} you can edit here.`}
      </p>
      {(m.repository || m.path) && (
        <p className="managed-box__where">
          {m.repository && <span>{m.repository}</span>}
          {m.path && <span>{m.path}</span>}
        </p>
      )}
      <div className="managed-box__actions">
        {m.webUrl && (
          <Button variant="outlined" icon="open_in_new" href={m.webUrl} target="_blank" rel="noopener noreferrer">
            Open the file
          </Button>
        )}
        {canCreate && (
          <Button variant="tonal" onClick={onCopyAsNew}>
            Copy as new
          </Button>
        )}
      </div>
    </div>
  );
}
