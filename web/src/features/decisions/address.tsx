import { useNavigate, useParams } from "@tanstack/react-router";
import { useEffect } from "react";
import { isApiError, useApprovalTarget, useRunTarget } from "@/api";
import type { Target } from "@/api";
import { Page } from "@/app/Page";
import { ForgeApprovalPage } from "@/features/forge";
import { Button } from "@/ui";

function Address({ title, query, to }: { title: string; query: { data?: Target; error: unknown; isError: boolean; refetch: () => unknown }; to: (t: Target) => { path: string; hash?: string } }) {
  const navigate = useNavigate();
  const data = query.data;
  useEffect(() => {
    if (!data || data.superseded) return;
    const t = to(data);
    void navigate({ to: t.path, hash: t.hash, replace: true });
  }, [data, navigate, to]);

  if (data?.superseded) {
    const t = to(data);
    return (
      <Page title={title}>
        <p className="type-body-medium">This approval was replaced: the agent pushed a newer version.</p>
        <div className="page__actions">
          <Button variant="filled" onClick={() => void navigate({ to: t.path, hash: t.hash, replace: true })}>
            Open the newer one
          </Button>
        </div>
      </Page>
    );
  }
  if (!query.isError) return <Page title={title}>{null}</Page>;
  const gone = isApiError(query.error) && query.error.code === "not_found";
  return (
    <Page title={title}>
      <p className="type-body-medium">{gone ? "This address does not exist (any more)." : "It could not be loaded."}</p>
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
  const query = useApprovalTarget(id);
  if (query.data?.forge) return <ForgeApprovalPage id={id} />;
  return <Address title="Opening" query={query} to={approvalPlace} />;
}

export function RunAddress() {
  const { id = "" } = useParams({ strict: false });
  return <Address title="Opening" query={useRunTarget(id)} to={runPlace} />;
}
