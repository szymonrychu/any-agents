import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { isApiError } from "@/api";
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

const FALLBACK_SECONDS = 15;

/** The words for a failed request: what failed, why in a sentence, what still works, Try again on the rhythm the server asked for. */
export function LoadProblem({ what, error, onRetry, works, matrix }: LoadProblemProps) {
  const api = isApiError(error) ? error : null;
  const notConnected = Boolean(matrix && api?.code === "unavailable");
  const unavailable = !notConnected && (api?.code === "unavailable" || api?.code === "offline");
  const wait = unavailable ? Math.max(1, Math.round((api?.retryAfterMs ?? FALLBACK_SECONDS * 1000) / 1000)) : null;
  const [left, setLeft] = useState(wait);
  const retry = useRef(onRetry);
  useEffect(() => {
    retry.current = onRetry;
  });
  useEffect(() => {
    if (wait === null) return;
    let n = wait;
    const t = setInterval(() => {
      n -= 1;
      if (n <= 0) {
        n = wait;
        retry.current();
      }
      setLeft(n);
    }, 1000);
    return () => clearInterval(t);
  }, [wait, error]);

  const serverWords = api?.detail && !/not built yet/i.test(api.detail) ? api.detail : MATRIX_SENTENCE;
  const sentence = notConnected ? serverWords : api?.code === "unavailable" ? "The server is not ready for this right now." : api?.code === "offline" ? "There is no connection to the server." : api ? api.message : "Something went wrong.";
  const technical = api ? [api.code, api.detail].filter(Boolean).join(": ") : error instanceof Error ? `${error.name}: ${error.message}` : "";
  return (
    <div className="load-problem" role="alert" data-testid="load-problem">
      <h2 className="type-title-medium">{notConnected ? "Matrix is not connected" : what}</h2>
      <p className="type-body-large">{sentence}</p>
      {works && !notConnected && <p className="type-body-medium load-problem__muted">{works}</p>}
      <div className="load-problem__row">
        <Button variant="tonal" icon="refresh" onClick={onRetry}>
          {notConnected ? "Check again" : "Try again"}
        </Button>
        {left !== null && left > 0 && <span className="type-body-medium load-problem__muted">Trying again in {left} {left === 1 ? "second" : "seconds"}.</span>}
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
      <h2 className="type-title-medium">Matrix is not connected</h2>
      <p className="type-body-large">{MATRIX_SENTENCE}</p>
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
  if (query.data !== undefined) return <>{children(query.data)}</>;
  if (query.isError || query.failureReason) return <LoadProblem what={what} error={query.error ?? query.failureReason} works={works} matrix={matrix} onRetry={() => void query.refetch()} />;
  return <>{loading ?? <Skeleton className="load-problem__skeleton" />}</>;
}
