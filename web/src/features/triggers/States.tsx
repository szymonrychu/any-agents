import type { ReactNode } from "react";
import { isApiError } from "@/api";
import { Button, Skeleton } from "@/ui";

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
      <p className="type-body-large trg-muted">{children}</p>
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

/** What failed and what to do. The technical text is one tap deeper. */
export function ErrorState({ what, error, onRetry }: ErrorStateProps) {
  const message = error instanceof Error ? error.message : "Something went wrong.";
  const technical = isApiError(error) ? [error.code, error.detail].filter(Boolean).join(": ") : error instanceof Error ? error.name : "";
  return (
    <div className="trg-empty" role="alert" data-testid="error-state">
      <h2 className="type-title-medium">{what}</h2>
      <p className="type-body-large trg-muted">{message}</p>
      <div>
        <Button variant="tonal" icon="refresh" onClick={onRetry}>
          Try again
        </Button>
      </div>
      {technical && (
        <details className="type-body-small trg-muted">
          <summary>Technical details</summary>
          <pre className="trg-pre">{technical}</pre>
        </details>
      )}
    </div>
  );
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
