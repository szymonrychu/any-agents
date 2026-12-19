import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { goToLogin, isApiError, isSigningIn, signInFailed } from "@/api";
import { Button, Skeleton } from "@/ui";
import "./loadProblem.css";

export interface LoadProblemProps {
  /** "The alert settings did not load" */
  what: string;
  error: unknown;
  onRetry: () => void;
  /** What still works while this does not, one sentence. */
  works?: string;
  /** Alerts and chats: a 503 means Matrix has no address yet. No countdown, "Check again", and the server's own sentence. */
  matrix?: boolean;
}

const MATRIX_SENTENCE = "Alerts and chats start working once Matrix is set up for this service.";

const START_SECONDS = 5;
const MAX_SECONDS = 60;

/** The wait before the nth automatic retry: Retry-After is the least, then it doubles up to a minute. */
export function retryDelay(attempt: number, retryAfterMs?: number | null): number {
  const least = Math.max(1, Math.round((retryAfterMs ?? 0) / 1000));
  return Math.max(least, Math.min(MAX_SECONDS, START_SECONDS * 2 ** attempt));
}

/** The words for a failed request: what failed, why in a sentence, what still works, Try again with a growing wait. */
export function LoadProblem({ what, error, onRetry, works, matrix }: LoadProblemProps) {
  const api = isApiError(error) ? error : null;
  const signedOut = api?.code === "unauthenticated";
  const failed = signedOut && signInFailed();
  const notConnected = Boolean(matrix && api?.code === "unavailable" && /not connected/i.test(api.detail ?? api.message ?? ""));
  const unavailable = !signedOut && !notConnected && (api?.code === "unavailable" || api?.code === "offline");
  const attempt = useRef(0);
  const [left, setLeft] = useState(() => retryDelay(0, api?.retryAfterMs));
  const retry = useRef(onRetry);
  useEffect(() => {
    retry.current = onRetry;
  });
  useEffect(() => {
    if (!unavailable) return;
    let n = retryDelay(attempt.current, api?.retryAfterMs);
    // a hidden tab does not count down and does not ask
    const t = setInterval(() => {
      if (document.hidden) return;
      n -= 1;
      if (n <= 0) {
        attempt.current += 1;
        setLeft(retryDelay(attempt.current, api?.retryAfterMs));
        clearInterval(t);
        retry.current();
        return;
      }
      setLeft(n);
    }, 1000);
    return () => clearInterval(t);
  }, [unavailable, api?.retryAfterMs, error]);

    const sentence = notConnected ? MATRIX_SENTENCE : api?.code === "unavailable" ? "The server is not ready for this right now." : api?.code === "offline" ? "There is no connection to the server." : api ? api.message : "Something went wrong.";
  const technical = api ? [api.code, api.detail].filter(Boolean).join(": ") : error instanceof Error ? `${error.name}: ${error.message}` : "";
  if (signedOut) {
    return (
      <div className="load-problem" role="alert" data-testid="load-problem">
        <h2 className="type-title-small">{isSigningIn() ? "Signing you in" : failed ? "Signing in did not work" : "You are not signed in"}</h2>
        {failed && !isSigningIn() && <p className="type-body-medium">The service still does not know you.</p>}
        {!isSigningIn() && (
          <div className="load-problem__row">
            <Button variant="filled" onClick={() => goToLogin()}>
              {failed ? "Try again" : "Sign in"}
            </Button>
          </div>
        )}
      </div>
    );
  }
  return (
    <div className="load-problem" role="alert" data-testid="load-problem">
      <h2 className="type-title-small">{notConnected ? "Matrix is not connected" : what}</h2>
      <p className="type-body-medium">{sentence}</p>
      {works && !notConnected && <p className="type-body-medium load-problem__muted">{works}</p>}
      <div className="load-problem__row">
        <Button variant="tonal" icon="refresh" onClick={onRetry}>
          {notConnected ? "Check again" : "Try again"}
        </Button>
        {unavailable && left > 0 && <span className="type-body-medium load-problem__muted">Trying again in {left} {left === 1 ? "second" : "seconds"}.</span>}
      </div>
      {technical && (
        <details className="type-body-small load-problem__muted">
          <summary>Technical details</summary>
          <pre className="load-problem__pre">{technical}</pre>
        </details>
      )}
    </div>
  );
}

/** The service has no Matrix address: the server says so in system_get, so nothing is asked of the chat or alert calls. */
export function MatrixNotConnected({ onCheck }: { onCheck: () => void }) {
  return (
    <div className="load-problem" data-testid="load-problem">
      <h2 className="type-title-small">Matrix is not connected</h2>
      <p className="type-body-medium">{MATRIX_SENTENCE}</p>
      <div className="load-problem__row">
        <Button variant="tonal" icon="refresh" onClick={onCheck}>
          Check again
        </Button>
      </div>
    </div>
  );
}

export interface QueryGateProps<T> {
  query: UseQueryResult<T>;
  what: string;
  works?: string;
  matrix?: boolean;
  /** Shown while the first answer is on its way. */
  loading?: ReactNode;
  children: (data: T) => ReactNode;
}

/** Loading, failing (also while the client is still retrying) and loaded, the same everywhere. */
export function QueryGate<T>({ query, what, works, matrix, loading, children }: QueryGateProps<T>) {
  if (query.data !== undefined) {
    const stale = query.isError || Boolean(query.failureReason);
    return (
      <>
        {stale && (
          <p className="type-body-medium load-problem__muted" role="status" data-testid="stale-line">
            This could not be refreshed{query.dataUpdatedAt ? `. It shows the data from ${new Date(query.dataUpdatedAt).toLocaleTimeString()}` : ""}.
          </p>
        )}
        {children(query.data)}
      </>
    );
  }
  if (query.isError || query.failureReason) return <LoadProblem what={what} error={query.error ?? query.failureReason} works={works} matrix={matrix} onRetry={() => void query.refetch()} />;
  return <>{loading ?? <Skeleton className="load-problem__skeleton" />}</>;
}
