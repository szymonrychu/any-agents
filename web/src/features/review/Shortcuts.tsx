import { Button, Dialog } from "@/ui";

const KEYS: [string, string][] = [
  ["j", "Next file"],
  ["k", "Previous file"],
  ["v", "Mark the file viewed or not viewed"],
  ["c", "Comment on the focused line, or the first change of the file"],
  ["?", "This list"],
];

export function Shortcuts({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} onClose={onClose} title="Keyboard shortcuts" actions={<Button variant="text" onClick={onClose}>Close</Button>}>
      <p className="type-body-medium">These work while focus is inside the review.</p>
      <dl className="review-keys">
        {KEYS.map(([k, what]) => (
          <div key={k} className="review-keys__row">
            <dt>
              <kbd>{k}</kbd>
            </dt>
            <dd className="type-body-medium">{what}</dd>
          </div>
        ))}
      </dl>
    </Dialog>
  );
}
