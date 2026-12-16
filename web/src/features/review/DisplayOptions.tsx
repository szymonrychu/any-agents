import { Button, Checkbox, Dialog } from "@/ui";
import type { ReviewPrefs } from "./prefs";

export interface DisplayOptionsProps {
  open: boolean;
  onClose: () => void;
  prefs: ReviewPrefs;
  onPrefs: (p: ReviewPrefs) => void;
  /** Split is only offered when the pane is wide enough. */
  canSplit: boolean;
  split: boolean;
  onShortcuts: () => void;
}

export function DisplayOptions({ open, onClose, prefs, onPrefs, canSplit, split, onShortcuts }: DisplayOptionsProps) {
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Display options"
      actions={
        <>
          <Button
            variant="text"
            onClick={() => {
              onClose();
              onShortcuts();
            }}
          >
            Keyboard shortcuts
          </Button>
          <Button variant="text" onClick={onClose}>
            Close
          </Button>
        </>
      }
    >
      <div className="review-display">
        <Checkbox checked={prefs.wrap} onChange={(wrap) => onPrefs({ ...prefs, wrap })} label="Wrap long lines" />
        <Checkbox checked={prefs.whitespace} onChange={(whitespace) => onPrefs({ ...prefs, whitespace })} label="Ignore whitespace changes" />
        {canSplit && <Checkbox checked={split} onChange={(on) => onPrefs({ ...prefs, mode: on ? "split" : "unified" })} label="Split view" />}
      </div>
    </Dialog>
  );
}
