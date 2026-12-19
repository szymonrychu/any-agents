import { useNavigate, useParams, useSearch } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { isApiError, useChange, useChangeSet } from "@/api";
import { Page } from "@/app/Page";
import { useHideNavBar } from "@/app/shellContext";
import { Button, Skeleton } from "@/ui";
import { ReviewScreen } from "./ReviewScreen";

/** After 300 ms of loading a skeleton shows; before that nothing, so a fast answer does not flash. */
function useAfter(ms: number, active: boolean): boolean {
  const [late, setLate] = useState(false);
  useEffect(() => {
    if (!active) return;
    const t = setTimeout(() => setLate(true), ms);
    return () => {
      clearTimeout(t);
      setLate(false);
    };
  }, [ms, active]);
  return late && active;
}

export default function Review() {
  const { sessionId = "" } = useParams({ strict: false });
  const { change } = useSearch({ strict: false }) as { change?: string };
  const navigate = useNavigate();
  useHideNavBar();
  const bySession = useChangeSet(change ? undefined : sessionId);
  const byId = useChange(change);
  const q = change ? byId : bySession;
  const late = useAfter(300, q.isPending);

  if (q.data) return <ReviewScreen key={`${sessionId}:${change ?? ""}`} sessionId={sessionId} initial={q.data} />;

  const back = (
    <Button variant="text" icon="arrow_back" onClick={() => void navigate({ to: "/agents/$sessionId", params: { sessionId } })}>
      Back to the session
    </Button>
  );
  if (q.isError) {
    const none = isApiError(q.error) && q.error.code === "not_found";
    return (
      <Page title="Review changes">
        <p className="type-body-medium">{none ? "This session has no changes to review." : "The changes could not be loaded."}</p>
        {!none && (
          <p className="type-body-medium">
            {q.error instanceof Error ? q.error.message : "The server did not answer."}
          </p>
        )}
        <div className="page__actions">
          {!none && (
            <Button variant="tonal" onClick={() => void q.refetch()}>
              Try again
            </Button>
          )}
          {back}
        </div>
      </Page>
    );
  }
  return (
    <Page title="Review changes">
      {late && (
        <div aria-busy="true" className="review-loading">
          <Skeleton />
          <Skeleton />
        </div>
      )}
    </Page>
  );
}
