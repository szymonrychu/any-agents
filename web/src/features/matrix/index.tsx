import { useState } from "react";
import { useCan, useMatrixChats, useMatrixRequests } from "@/api";
import { Page } from "@/app/Page";
import { Banner, Button, Skeleton } from "@/ui";
import type { ReactNode } from "react";
import { ChatCard, RequestCard } from "./cards";
import { groupChats, splitRequests } from "./model";
import "./rows.css";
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
          <Section title="Chats that wait for you" empty="No chat waits for you." items={groups.waiting} notice={groups.waiting[0]?.names.notice}>
            {(c, i) => <ChatCard key={c.roomId} chat={c} primary={i === 0} canAllow={canAllow} canBlock={canBlock} onSaid={setSaid} />}
          </Section>
          <Section title="Requests of agents" empty="No agent asks for anything." items={reqs.waiting} notice={reqs.waiting[0]?.names.notice}>
            {(r, i) => <RequestCard key={r.id} request={r} primary={i === 0 && groups.waiting.length === 0} canApprove={canApprove} canReject={canReject} onSaid={setSaid} />}
          </Section>
          <Section title="Allowed chats" empty="No chat is allowed yet." items={groups.allowed} notice={groups.allowed[0]?.names.notice}>
            {(c) => <ChatCard key={c.roomId} chat={c} canAllow={canAllow} canBlock={canBlock} onSaid={setSaid} />}
          </Section>
          <Section title="Blocked chats" empty="No chat is blocked." items={groups.blocked} notice={groups.blocked[0]?.names.notice}>
            {(c) => <ChatCard key={c.roomId} chat={c} canAllow={canAllow} canBlock={canBlock} onSaid={setSaid} />}
          </Section>
          {reqs.decided.length > 0 && (
            <details className="matrix__decided">
              <summary className="type-title-small">Requests decided before ({reqs.decided.length})</summary>
              <div className="rows">
                {reqs.decided.map((r) => (
                  <RequestCard key={r.id} request={r} canApprove={false} canReject={false} onSaid={setSaid} />
                ))}
              </div>
            </details>
          )}
        </>
      )}
    </Page>
  );
}

function Section<T>({ title, empty, items, notice, children }: { title: string; empty: string; items: T[]; notice?: string; children: (item: T, index: number) => ReactNode }) {
  return (
    <section className="matrix__section" aria-label={title}>
      <h2 className="type-title-medium">
        {title} ({items.length})
      </h2>
      {items.length === 0 ? <p className="type-body-medium matrix__empty">{empty}</p> : <div className="rows">{items.map(children)}</div>}
      {items.length > 0 && notice && <p className="type-body-small matrix__notice">{notice}</p>}
    </section>
  );
}
