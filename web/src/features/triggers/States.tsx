import type { ReactNode } from "react";
import { LoadProblem } from "@/app/LoadProblem";
import { Skeleton } from "@/ui";

export interface EmptyStateProps {
  title: string;
  children: ReactNode;
  /** The one action, when the person may take it. */
  action?: ReactNode;
}

/** What goes here, and the one thing to do about it. */
export function EmptyState({ title, children, action }: EmptyStateProps) {
  return (
    <div className="trg-empty" data-testid="empty-state">
      <h2 className="type-title-medium">{title}</h2>
      <p className="type-body-medium trg-muted">{children}</p>
      {action && <div>{action}</div>}
    </div>
  );
}

export interface ErrorStateProps {
  /** "The webhooks did not load" */
  what: string;
  error: unknown;
  onRetry: () => void;
}

/** What failed and what to do: the shared load problem, with Try again on the server's rhythm. */
export function ErrorState({ what, error, onRetry }: ErrorStateProps) {
  return <LoadProblem what={what} error={error} onRetry={onRetry} />;
}

/** Rows that stand where the list will be. Shown only after the wait is long enough to notice. */
export function ListSkeleton({ rows = 4 }: { rows?: number }) {
  return (
    <div className="trg-skeleton" aria-hidden="true" data-testid="list-skeleton">
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="trg-skeleton__row" />
      ))}
    </div>
  );
}
