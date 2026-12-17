import type { ChangeSet } from "@/api";
import { Banner, Button, Checkbox, Isolate } from "@/ui";
import { hiddenPlaceText, plural, sendBackLabel } from "./model";

export interface ApproveBarProps {
  target: string;
  comments: number;
  busy: "approve" | "sendback" | null;
  /** Why the buttons are off without a request running, in words. */
  offReason: string | null;
  stale: { commits: number; onShow: () => void } | null;
  decided: { sentence: string; onBack: () => void } | null;
  error: string | null;
  /** Parts the diff does not show: listed with the tick that must be given before approving. */
  hidden: { label: string; acknowledged: boolean; onAcknowledge: (v: boolean) => void } | null;
  onApprove: () => void;
  onSendBack: () => void;
}

/** The decision, docked at the bottom: the target in words, then the two buttons. */
export function ApproveBar({ target, comments, busy, offReason, stale, decided, error, hidden, onApprove, onSendBack }: ApproveBarProps) {
  if (decided) {
    return (
      <div className="review-bar" data-snackbar-dock="" role="group" aria-label="Decision">
        <Banner tone="info" actions={<Button variant="outlined" onClick={decided.onBack}>Back to the session</Button>}>
          {decided.sentence}
        </Banner>
      </div>
    );
  }
  if (stale) {
    return (
      <div className="review-bar" data-snackbar-dock="" role="group" aria-label="Decision">
        <Banner tone="warning" actions={<Button variant="tonal" onClick={stale.onShow}>Show new version</Button>}>
          The agent added {plural(stale.commits, "commit")}. Approving is off until you show the new version.
        </Banner>
      </div>
    );
  }
  const missingTick = hidden !== null && !hidden.acknowledged;
  const off = busy !== null || offReason !== null;
  const approveOff = off || missingTick;
  const reasonId = "review-bar-reason";
  return (
    <div className="review-bar" data-snackbar-dock="" role="group" aria-label="Decision">
      {error && <Banner tone="error">{error}</Banner>}
      {hidden && (
        <div className="review-bar__hidden">
          <Checkbox checked={hidden.acknowledged} onChange={hidden.onAcknowledge} label={hidden.label} />
        </div>
      )}
      <div className="review-bar__main">
        <p className="review-bar__target type-body-medium" id={reasonId}>
          {offReason ?? (missingTick ? "Tick the box above to approve." : target)}
        </p>
        <div className="review-bar__buttons">
          <Button variant="outlined" size="medium" disabled={off} onClick={onSendBack} aria-describedby={reasonId}>
            {sendBackLabel(comments, busy === "sendback")}
          </Button>
          <Button variant="filled" size="medium" disabled={approveOff} onClick={onApprove} aria-describedby={reasonId}>
            {busy === "approve" ? "Pushing" : "Approve and push"}
          </Button>
        </div>
      </div>
    </div>
  );
}

const CHECK_WORD: Record<string, string> = { success: "passed", failure: "failed", pending: "running", running: "running" };

/** What the person should know about the change before the files: warnings, checks, force push, a failed push, an old base. */
export function ChangeFacts({ cs, live }: { cs: ChangeSet; live: ChangeSet }) {
  const cut = cs.warningTotals.filter((t) => cs.warnings.filter((w) => w.code === t.code).length < t.count);
  const upstreamMoved = live.upstreamSha !== cs.upstreamSha || live.state === "stale";
  return (
    <div className="review__facts type-body-medium">
      {cs.force && <Banner tone="warning">This is a force push. It replaces commits on the target branch.</Banner>}
      {cs.pushError && <Banner tone="error">The push failed: <Isolate>{cs.pushError}</Isolate></Banner>}
      {upstreamMoved && <Banner tone="warning">The target branch has moved on since this change was made.</Banner>}
      {cs.warnings.length > 0 && (
        <section aria-label="Warnings">
          <ul className="review__warnings">
            {cs.warnings.map((w, i) => (
              <li key={i}>
                <Isolate>{w.message.charAt(0).toUpperCase() + w.message.slice(1)}</Isolate>
                {w.path ? <> (<Isolate>{w.path}</Isolate>{w.line ? `, line ${w.line}` : ""})</> : null}
              </li>
            ))}
          </ul>
          {cut.length > 0 && <p className="type-body-small">Only the first of each kind are listed: {cut.map((t) => `${t.count} of ${t.code}`).join(", ")}.</p>}
        </section>
      )}
      {cs.hidden.count > 0 && (
        <section className="review__hidden" role="group" aria-label="Hidden parts">
          <p>An agent can write code that looks like a secret on purpose, so these parts are not shown in the diff:</p>
          <ul className="type-body-small">
            {cs.hidden.places.map((p, i) => (
              <li key={i}>
                <Isolate>{hiddenPlaceText(p)}</Isolate>
              </li>
            ))}
            {cs.hidden.count > cs.hidden.places.length && <li>and {cs.hidden.count - cs.hidden.places.length} more</li>}
          </ul>
        </section>
      )}
      {cs.checks.length > 0 && (
        <p className="type-body-small">
          Checks: {cs.checks.map((c) => `${c.name} ${CHECK_WORD[c.state] ?? c.state}`).join(", ")}
        </p>
      )}
    </div>
  );
}
