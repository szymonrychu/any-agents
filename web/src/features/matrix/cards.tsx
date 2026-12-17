import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useAllowChat, useApproveRequest, useBlockChat, useConfigObjects, useRejectRequest } from "@/api";
import type { AgentRef, MatrixChat, MatrixRequest, MatrixTrigger } from "@/api";
import { Button, Dialog, RadioGroup, Select } from "@/ui";
import { PlainName } from "./PlainName";
import { actionWords, chatResultWords, failureWords, needsWords, requestResultWords, triggerWords } from "./model";

type Said = (v: { text: string; ok: boolean }) => void;

/** The names of a chat, all of them written by strangers. */
function Names({ chat }: { chat: MatrixChat }) {
  const n = chat.names;
  return (
    <dl className="matrix__names">
      {n.title && (
        <>
          <dt>Chat</dt>
          <dd>
            <PlainName>{n.title}</PlainName>
          </dd>
        </>
      )}
      {n.inviteName && (
        <>
          <dt>Invited as</dt>
          <dd>
            <PlainName>{n.inviteName}</PlainName>
          </dd>
        </>
      )}
      {n.inviter && (
        <>
          <dt>Invited by</dt>
          <dd>
            <PlainName>{n.inviter}</PlainName>
          </dd>
        </>
      )}
      {n.waiting.length > 0 && (
        <>
          <dt>Waiting</dt>
          <dd>
            <ul className="matrix__people">
              {n.waiting.map((p) => (
                <li key={p.userId}>
                  <PlainName>{p.name}</PlainName>, {p.messages === 1 ? "1 message" : `${p.messages} messages`}
                </li>
              ))}
            </ul>
          </dd>
        </>
      )}
    </dl>
  );
}

export function ChatCard({ chat, canAllow, canBlock, primary = false, onSaid }: { chat: MatrixChat; canAllow: boolean; canBlock: boolean; primary?: boolean; onSaid: Said }) {
  const allow = useAllowChat(chat.roomId);
  const block = useBlockChat(chat.roomId);
  const [asking, setAsking] = useState(false);
  const waiting = chat.needsYou.length > 0;
  const blocked = !chat.access.allowed && !waiting;
  const busy = allow.isPending || block.isPending;
  return (
    <div className="tonal-row matrix__card">
      <div className="matrix__body">
        <p className="type-title-small">{chat.kind === "Direct" ? "Direct chat" : chat.kind === "Group" ? `Group of ${chat.memberCount}` : `${chat.kind} chat`}</p>
        <Names chat={chat} />
        {waiting && <p className="type-body-medium">{needsWords(chat.needsYou).replace(/^./, (c) => c.toUpperCase())}.</p>}
        {!waiting && chat.agent && <p className="type-body-medium">Answered by {chat.agent.namespace}/{chat.agent.name}.</p>}
        {blocked && <p className="type-body-medium">{chat.access.rule ? `Kept shut by the rule ${chat.access.rule}.` : "Kept shut."} To unblock it, delete the rule in <Link to="/settings/$kind" params={{ kind: "matrixaccessrules" }}>the access rules</Link>.</p>}
        {chat.encrypted && <p className="type-body-medium">Encrypted: it cannot be allowed.</p>}
      </div>
      <div className="matrix__actions">
        {canAllow && !chat.encrypted && chat.access.allowed === false && (
          <Button variant={primary ? "filled" : "tonal"} size="medium" disabled={busy} onClick={() => setAsking(true)}>
            Allow
          </Button>
        )}
        {canBlock && !blocked && (
          <Button
            variant="tonal"
            size="medium"
            disabled={busy}
            onClick={() =>
              block.mutate(chat.seen, {
                onSuccess: (r) => onSaid({ text: chatResultWords(r), ok: true }),
                onError: (e) => onSaid({ text: failureWords(e), ok: false }),
              })
            }
          >
            Block
          </Button>
        )}
      </div>
      {asking && (
        <AllowDialog
          chat={chat}
          busy={allow.isPending}
          onCancel={() => setAsking(false)}
          onAllow={(agent, trigger) =>
            allow.mutate(
              { seen: chat.seen, ...(agent ? { agent } : {}), trigger },
              {
                onSuccess: (r) => {
                  setAsking(false);
                  onSaid({ text: chatResultWords(r), ok: true });
                },
                onError: (e) => {
                  setAsking(false);
                  onSaid({ text: failureWords(e), ok: false });
                },
              },
            )
          }
        />
      )}
    </div>
  );
}

const ref = (a: AgentRef): string => `${a.namespace}/${a.name}`;

function AllowDialog({ chat, busy, onCancel, onAllow }: { chat: MatrixChat; busy: boolean; onCancel: () => void; onAllow: (agent: AgentRef | undefined, trigger: MatrixTrigger) => void }) {
  const agents = useConfigObjects("agents");
  const options = (agents.data ?? []).map((a) => ({ namespace: a.namespace, name: a.name }));
  const [pick, setPick] = useState(chat.agent ? ref(chat.agent) : "");
  const [trigger, setTrigger] = useState<MatrixTrigger>(chat.kind === "Direct" ? "All" : "Mention");
  const chosen = options.find((o) => ref(o) === (pick || (options[0] ? ref(options[0]) : "")));
  return (
    <Dialog
      open
      onClose={onCancel}
      title="Allow this chat"
      actions={
        <>
          <Button variant="text" onClick={onCancel}>
            Cancel
          </Button>
          <Button variant="text" disabled={busy || !(chosen ?? chat.agent)} onClick={() => onAllow(chosen ?? chat.agent ?? undefined, trigger)}>
            Allow
          </Button>
        </>
      }
    >
      <div className="matrix__allow">
        <p className="type-body-medium">
          The agent you pick can read and answer this chat, and so can anyone in it write to the agent.
        </p>
        {agents.isPending ? (
          <p className="type-body-medium">Loading the agents...</p>
        ) : options.length === 0 && !chat.agent ? (
          <p className="type-body-medium">There is no agent to pick. Create one in the settings first.</p>
        ) : (
          <Select label="Agent" value={chosen ? ref(chosen) : ""} options={options.map((o) => ({ value: ref(o), label: ref(o) }))} onChange={setPick} />
        )}
        <RadioGroup
          label="It answers"
          value={trigger}
          onChange={(v) => setTrigger(v as MatrixTrigger)}
          options={(["Mention", "All"] as const).map((t) => ({ value: t, label: triggerWords(t) }))}
        />
      </div>
    </Dialog>
  );
}

export function RequestCard({ request, canApprove, canReject, primary = false, onSaid }: { request: MatrixRequest; canApprove: boolean; canReject: boolean; primary?: boolean; onSaid: Said }) {
  const approve = useApproveRequest(request.id);
  const reject = useRejectRequest(request.id);
  const candidates = request.state === "Candidates";
  const [pick, setPick] = useState("");
  const open = request.state === "PendingConfirmation" || candidates;
  const busy = approve.isPending || reject.isPending;
  const n = request.names;
  return (
    <div className="tonal-row matrix__card">
      <div className="matrix__body">
        <p className="type-title-small">
          {request.agent ? ref(request.agent) : "An agent"} asks {actionWords(request.action)}
        </p>
        <dl className="matrix__names">
          {n.target && (
            <>
              <dt>Who</dt>
              <dd>
                <PlainName>{n.target}</PlainName>
              </dd>
            </>
          )}
          {n.chatTitle && (
            <>
              <dt>Chat</dt>
              <dd>
                <PlainName>{n.chatTitle}</PlainName>
              </dd>
            </>
          )}
        </dl>
        {candidates && (
          <RadioGroup
            className="matrix__pick"
            label="Which person"
            value={pick}
            onChange={setPick}
            options={n.candidates.map((c) => ({ value: c.pick, label: c.name }))}
          />
        )}
        {!open && <p className="type-body-medium">{request.state === "Rejected" ? "Rejected" : request.state === "Failed" ? "Failed" : "Decided"}{request.reason ? `: ${request.reason}` : "."}</p>}
      </div>
      {open && (
        <div className="matrix__actions">
          {canApprove && (
            <Button
              variant={primary ? "filled" : "tonal"}
              size="medium"
              disabled={busy || (candidates && !pick)}
              onClick={() =>
                approve.mutate(
                  { seen: request.seen, ...(candidates ? { pick } : {}) },
                  { onSuccess: (r) => onSaid({ text: requestResultWords(r), ok: true }), onError: (e) => onSaid({ text: failureWords(e), ok: false }) },
                )
              }
            >
              Approve
            </Button>
          )}
          {canReject && (
            <Button
              variant="tonal"
              size="medium"
              disabled={busy}
              onClick={() => reject.mutate(request.seen, { onSuccess: (r) => onSaid({ text: requestResultWords(r), ok: true }), onError: (e) => onSaid({ text: failureWords(e), ok: false }) })}
            >
              Reject
            </Button>
          )}
        </div>
      )}
    </div>
  );
}
