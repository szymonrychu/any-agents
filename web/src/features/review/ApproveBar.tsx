import { Banner, Button } from "@/ui";
import { plural, sendBackLabel } from "./model";

export interface ApproveBarProps {
  target: string;
  comments: number;
  busy: "approve" | "sendback" | null;
  /** Why the buttons are off without a request running, in words. */
  offReason: string | null;
  stale: { commits: number; onShow: () => void } | null;
  decided: { sentence: string; onBack: () => void } | null;
  error: string | null;
  onApprove: () => void;
  onSendBack: () => void;
}

/** The decision, docked at the bottom: the target in words, then the two buttons. */
export function ApproveBar({ target, comments, busy, offReason, stale, decided, error, onApprove, onSendBack }: ApproveBarProps) {
  if (decided) {
    return (
      <div className="review-bar" data-snackbar-dock="" role="group" aria-label="Decision">
        <Banner tone="info" actions={<Button variant="outlined" onClick={decided.onBack}>Back to the session</Button>}>
          {decided.sentence}
        </Banner>
      </div>
    );
  }
  const off = busy !== null || offReason !== null || stale !== null;
  const reasonId = "review-bar-reason";
  return (
    <div className="review-bar" data-snackbar-dock="" role="group" aria-label="Decision">
      {stale && (
        <Banner tone="warning" actions={<Button variant="tonal" onClick={stale.onShow}>Show new version</Button>}>
          The agent added {plural(stale.commits, "commit")}. Approving is off until you show the new version.
        </Banner>
      )}
      {error && <Banner tone="error">{error}</Banner>}
      <div className="review-bar__main">
        <p className="review-bar__target type-body-medium" id={reasonId}>
          {offReason ?? target}
        </p>
        <div className="review-bar__buttons">
          <Button variant="outlined" size="medium" disabled={off} onClick={onSendBack} aria-describedby={reasonId}>
            {sendBackLabel(comments, busy === "sendback")}
          </Button>
          <Button variant="filled" size="medium" disabled={off} onClick={onApprove} aria-describedby={reasonId}>
            {busy === "approve" ? "Pushing" : "Approve and push"}
          </Button>
        </div>
      </div>
    </div>
  );
}
