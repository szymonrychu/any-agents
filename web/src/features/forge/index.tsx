import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { ForgeApproval } from "@/api";
import { isApiError, useCan, useChange, useConnection, useDashboard, useDecideForge, useForgeApproval, useMe } from "@/api";
import { Page } from "@/app/Page";
import { useHideNavBar } from "@/app/shellContext";
import { nextDecision } from "@/features/review/model";
import { ApproveBar } from "@/features/review/ApproveBar";
import { ReviewScreen } from "@/features/review/ReviewScreen";
import { SendBackSheet } from "@/features/review/SendBackSheet";
import { Banner, Button, Skeleton, useSnackbar } from "@/ui";
import { ForgeHead } from "./ForgeHead";
import { approveLabel, forgeOffReason, forgeStateSentence, forgeTarget, rejectLabel } from "./model";
import "./forge.css";

/** A call without its changes: the head above and the decision below, with the reason the changes are not shown. */
function ForgeOnly({ approval: a, top, now }: { approval: ForgeApproval; top: React.ReactNode; now: number }) {
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const connection = useConnection();
  const dashboard = useDashboard();
  const me = useMe();
  const canDecide = useCan("approval_decide");
  const decide = useDecideForge(a.id);
  const [rejecting, setRejecting] = useState(false);
  const [rejectError, setRejectError] = useState<string | null>(null);
  const [barError, setBarError] = useState<string | null>(null);
  const offline = connection.state !== "live";
  const offReason = offline ? "No connection. Deciding is off until it is back." : !canDecide ? "You are not allowed to decide this." : null;
  const back = a.sessionId ? "Back to the session" : "Back to the dashboard";
  const goBack = () => (a.sessionId ? void navigate({ to: "/agents/$sessionId", params: { sessionId: a.sessionId } }) : void navigate({ to: "/" }));
  const sentence = decide.isPending ? null : forgeStateSentence(a, now, me.data?.name);
  const done = (message: string) => {
    const next = nextDecision(dashboard.data?.attention ?? [], a.sessionId ?? "");
    snackbar.show({ message, action: next ? { label: next.label, onClick: () => void navigate({ to: next.to, params: next.params as never }) } : undefined });
  };
  return (
    <Page title="Approve a call" back={{ to: a.sessionId ? `/agents/${encodeURIComponent(a.sessionId)}` : "/", label: back }}>
      <div className="forge__only">
        {top}
        <Banner tone="info">The changes cannot be shown: the server holds none for this call.</Banner>
        <div className="forge__bar">
          <ApproveBar
            target={forgeTarget(a, false)}
            comments={0}
            busy={decide.isPending ? (decide.variables?.approve ? "approve" : "sendback") : null}
            offReason={offReason}
            approveOffReason={forgeOffReason(a, null)}
            stale={null}
            decided={sentence ? { sentence, onBack: goBack, backLabel: back } : null}
            error={barError}
            hidden={null}
            lost={null}
            labels={{ approve: approveLabel(a), approving: "Approving", reject: rejectLabel }}
            onApprove={() => {
              setBarError(null);
              decide.mutate(
                { approve: true },
                { onSuccess: () => done("Approved"), onError: (e) => !(isApiError(e) && e.code === "conflict") && setBarError("Could not approve. Try again.") },
              );
            }}
            onSendBack={() => {
              setRejectError(null);
              setRejecting(true);
            }}
          />
        </div>
      </div>
      {rejecting && (
        <SendBackSheet
          comments={[]}
          busy={decide.isPending}
          error={rejectError}
          words={{ title: "Reject", busy: "Rejecting", noteOptional: true }}
          onSend={(note) =>
            decide.mutate(
              { approve: false, ...(note ? { comment: note } : {}) },
              {
                onSuccess: () => {
                  setRejecting(false);
                  done("Rejected");
                },
                onError: (e) => (isApiError(e) && e.code === "conflict" ? setRejecting(false) : setRejectError("Could not reject it. Try again.")),
              },
            )
          }
          onCancel={() => setRejecting(false)}
          onDelete={() => undefined}
          onEdit={() => undefined}
        />
      )}
    </Page>
  );
}

/** The page of an agent's call to open or merge a pull request: what is asked, the files of it, and the decision. */
export function ForgeApprovalPage({ id }: { id: string }) {
  useHideNavBar();
  const q = useForgeApproval(id);
  const a = q.data;
  const change = useChange(a?.changeId ?? undefined);
  const [now] = useState(Date.now);

  if (!a) {
    if (q.isError) {
      const gone = isApiError(q.error) && q.error.code === "not_found";
      return (
        <Page title="Approve a call">
          <p className="type-body-medium">{gone ? "This address does not exist (any more)." : "It could not be loaded."}</p>
          {!gone && (
            <Button variant="tonal" onClick={() => void q.refetch()}>
              Try again
            </Button>
          )}
        </Page>
      );
    }
    return (
      <Page title="Approve a call">
        <div aria-busy="true">
          <Skeleton />
          <Skeleton />
        </div>
      </Page>
    );
  }

  const top = <ForgeHead approval={a} now={now} />;
  if (a.changeId && change.data) return <ReviewScreen key={a.changeId} sessionId={a.sessionId} initial={change.data} forge={{ approval: a, top }} />;
  if (a.changeId && change.isPending) {
    return (
      <Page title="Approve a call">
        {top}
        <div aria-busy="true">
          <Skeleton />
        </div>
      </Page>
    );
  }
  if (a.changeId) {
    return (
      <Page title="Approve a call">
        {top}
        <Banner tone="error">The changes of this call could not be loaded, so it cannot be approved now.</Banner>
        <Button variant="tonal" onClick={() => void change.refetch()}>
          Try again
        </Button>
      </Page>
    );
  }
  return <ForgeOnly approval={a} top={top} now={now} />;
}
