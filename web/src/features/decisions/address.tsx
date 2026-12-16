import { useNavigate, useParams } from "@tanstack/react-router";
import { useEffect } from "react";
import { isApiError, useApprovalTarget, useRunTarget } from "@/api";
import type { Target } from "@/api";
import { Page } from "@/app/Page";
import { Button } from "@/ui";

function Address({ title, query, to }: { title: string; query: { data?: Target; error: unknown; isError: boolean; refetch: () => unknown }; to: (t: Target) => { path: string; hash?: string } }) {
  const navigate = useNavigate();
  const data = query.data;
  useEffect(() => {
    if (!data) return;
    const t = to(data);
    void navigate({ to: t.path, hash: t.hash, replace: true });
  }, [data, navigate, to]);

  if (!query.isError) return <Page title={title}>{null}</Page>;
  const gone = isApiError(query.error) && query.error.code === "not_found";
  return (
    <Page title={title}>
      <p className="type-body-large">{gone ? "This address does not exist (any more)." : "It could not be loaded."}</p>
      <div className="page__actions">
        {!gone && (
          <Button variant="tonal" onClick={() => void query.refetch()}>
            Try again
          </Button>
        )}
        <Button variant="text" onClick={() => void navigate({ to: "/" })}>
          Go to the dashboard
        </Button>
      </div>
    </Page>
  );
}

const session = (id: string) => `/agents/${encodeURIComponent(id)}`;

/** Where an approval is shown: a push in the review, a question or tool call in its session. Decided ones go to the same place, which says so. */
const approvalPlace = (t: Target) => {
  if (!t.sessionId) return { path: "/" };
  if (t.changeId) return { path: `${session(t.sessionId)}/review` };
  return { path: session(t.sessionId), hash: t.settled ? undefined : "decision" };
};

const runPlace = (t: Target) => (t.sessionId ? { path: session(t.sessionId), hash: undefined } : { path: "/" });

export function ApprovalAddress() {
  const { id = "" } = useParams({ strict: false });
  return <Address title="Opening" query={useApprovalTarget(id)} to={approvalPlace} />;
}

export function RunAddress() {
  const { id = "" } = useParams({ strict: false });
  return <Address title="Opening" query={useRunTarget(id)} to={runPlace} />;
}
