import { LoadProblem } from "@/app/LoadProblem";
import { Skeleton } from "@/ui";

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
