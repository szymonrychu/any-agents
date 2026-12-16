import { useHideNavBar } from "@/app/shellContext";
import { Button } from "@/ui";

export interface ChangeBarProps {
  count: number;
  onDiscard: () => void;
  onSave: () => void;
  saving?: boolean;
  /** The reason the save is off, shown as the button's description. */
  blockedReason?: string;
}

/**
 * The bottom bar of an edit: "2 changes", Discard, Save. Sticks to the bottom of the pane; on a phone it takes
 * the place of the navigation bar. Only exists while there is something to save.
 */
export function ChangeBar({ count, onDiscard, onSave, saving, blockedReason }: ChangeBarProps) {
  useHideNavBar(true);
  return (
    <div className="trg-bar" data-snackbar-dock="" role="region" aria-label="Unsaved changes">
      <p className="trg-bar__count type-title-small" aria-live="off">
        {count} {count === 1 ? "change" : "changes"}
      </p>
      {blockedReason && (
        <p id="trg-bar-reason" className="visually-hidden">
          {blockedReason}
        </p>
      )}
      <div className="trg-bar__actions">
        <Button variant="text" onClick={onDiscard} disabled={saving}>
          Discard
        </Button>
        <Button
          variant="filled"
          onClick={onSave}
          disabled={saving || !!blockedReason}
          disabledInteractive={!!blockedReason}
          aria-describedby={blockedReason ? "trg-bar-reason" : undefined}
        >
          {saving ? "Saving" : "Save"}
        </Button>
      </div>
    </div>
  );
}
