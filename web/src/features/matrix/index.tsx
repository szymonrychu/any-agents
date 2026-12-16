import { useState } from "react";
import { useCan, useMatrixChats, useMatrixRequests } from "@/api";
import { Page } from "@/app/Page";
import { Banner, Button, Skeleton } from "@/ui";
import { ChatCard, RequestCard } from "./cards";
import { groupChats, splitRequests } from "./model";
import "./matrix.css";

export default function MatrixPage() {
  const chats = useMatrixChats();
  const requests = useMatrixRequests();
  const canAllow = useCan("matrix_chat_allow");
  const canBlock = useCan("matrix_chat_block");
  const canApprove = useCan("matrix_request_approve");
  const canReject = useCan("matrix_request_reject");
  const [said, setSaid] = useState<{ text: string; ok: boolean } | null>(null);

  const groups = groupChats(chats.data ?? []);
  const reqs = splitRequests(requests.data ?? []);
  const waitingCount = groups.waiting.length + reqs.waiting.length;
  const sentence = chats.data && requests.data ? (waitingCount === 0 ? "Nothing waits for you." : `${waitingCount} ${waitingCount === 1 ? "thing waits" : "things wait"} for you.`) : undefined;

  return (
    <Page title="Chats and requests" subtitle={sentence}>
      {said && (
        <Banner tone={said.ok ? "info" : "error"} actions={<Button variant="text" onClick={() => setSaid(null)}>Dismiss</Button>}>
          {said.text}
        </Banner>
      )}
      {(chats.isPending || requests.isPending) && <Skeleton className="editor-loading__a" />}
      {chats.isError && (
        <Banner tone="error" title="Could not load the chats" actions={<Button variant="text" onClick={() => void chats.refetch()}>Try again</Button>}>
          {chats.error.message}
        </Banner>
      )}
      {requests.isError && (
        <Banner tone="error" title="Could not load the requests" actions={<Button variant="text" onClick={() => void requests.refetch()}>Try again</Button>}>
          {requests.error.message}
        </Banner>
      )}
      {chats.data && (
        <>
          <Section title="Chats that wait for you" empty="No chat waits for you." items={groups.waiting}>
            {(c) => <ChatCard key={c.roomId} chat={c} canAllow={canAllow} canBlock={canBlock} onSaid={setSaid} />}
          </Section>
          <Section title="Requests of agents" empty="No agent asks for anything." items={reqs.waiting}>
            {(r) => <RequestCard key={r.id} request={r} canApprove={canApprove} canReject={canReject} onSaid={setSaid} />}
          </Section>
          <Section title="Allowed chats" empty="No chat is allowed yet." items={groups.allowed}>
            {(c) => <ChatCard key={c.roomId} chat={c} canAllow={canAllow} canBlock={canBlock} onSaid={setSaid} />}
          </Section>
          <Section title="Blocked chats" empty="No chat is blocked." items={groups.blocked}>
            {(c) => <ChatCard key={c.roomId} chat={c} canAllow={canAllow} canBlock={canBlock} onSaid={setSaid} />}
          </Section>
          {reqs.decided.length > 0 && (
            <details className="matrix__decided">
              <summary className="type-title-small">Requests decided before ({reqs.decided.length})</summary>
              {reqs.decided.map((r) => (
                <RequestCard key={r.id} request={r} canApprove={false} canReject={false} onSaid={setSaid} />
              ))}
            </details>
          )}
        </>
      )}
    </Page>
  );
}

function Section<T>({ title, empty, items, children }: { title: string; empty: string; items: T[]; children: (item: T) => React.ReactNode }) {
  return (
    <section className="matrix__section" aria-label={title}>
      <h2 className="type-title-medium">
        {title} ({items.length})
      </h2>
      {items.length === 0 ? <p className="type-body-medium matrix__empty">{empty}</p> : items.map(children)}
    </section>
  );
}
