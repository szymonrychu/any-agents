import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import type { RefObject } from "react";
import type { AnswerInput, AttentionItem, ChangeSet, Session } from "@/api";
import { isApiError, useAnswerQuestion, useAnswering, useDashboard, useDecideTool, useSendBackChangeSet } from "@/api";
import { forgeLabel, nextDecision, nextPhrase, targetOf } from "@/features/dashboard/model";
import { Button, Dialog, FilterChip, TextArea, TextField, useSnackbar } from "@/ui";
import { CodeBlock } from "./CodeBlock";
import { OFFLINE_REASON, useOnline } from "./Connection";
import { inputText } from "./lib/transcript";
import type { ApprovalItem, ForgeAttention, Pending, QuestionItem } from "./lib/transcript";
import { plural } from "./lib/format";

/**
 * The shell moves focus to the page heading right after a navigation (in a microtask after the first render),
 * so the decision takes it a moment later.
 */
function useFocusFirst(ref: RefObject<HTMLElement | null>, active: boolean | undefined) {
  useEffect(() => {
    if (!active) return;
    const t = setTimeout(() => ref.current?.focus(), 60);
    return () => clearTimeout(t);
  }, [ref, active]);
}

/** After an action: the result, and the next open decision if there is one. */
export function useAfterDecision(session: Session) {
  const snackbar = useSnackbar();
  const navigate = useNavigate();
  const attention = useDashboard().data?.attention;
  return (result: string) => {
    const next: AttentionItem | null = nextDecision((attention ?? []).filter((a) => a.sessionId !== session.id));
    const target = next ? targetOf(next) : null;
    snackbar.show({
      message: next ? `${result}. Next: ${nextPhrase(next)}` : result,
      action: target ? { label: "Open", onClick: () => void navigate({ to: target.path, hash: target.hash, state: { from: "dashboard" } }) } : undefined,
    });
  };
}

function errorText(e: unknown): string {
  return isApiError(e) || e instanceof Error ? e.message : "That did not work.";
}

interface BlockProps {
  session: Session;
  /** Move focus to the first control when the block appears (the dashboard opened it). */
  autoFocus: boolean;
  /** Called when the decision is made, so focus can move on. */
  onDone: () => void;
}

function Shell({ title, children, offline }: { title: string; children: React.ReactNode; offline: boolean }) {
  return (
    <section className="decision-block" aria-labelledby="decision-title" id="decision">
      <h2 id="decision-title" className="type-title-small">
        {title}
      </h2>
      {children}
      {offline && <p className="type-body-small decision-block__why">{OFFLINE_REASON} Decisions need the server.</p>}
    </section>
  );
}

function PushBlock({ session, changeSet, autoFocus, onDone }: BlockProps & { changeSet: ChangeSet }) {
  const navigate = useNavigate();
  const online = useOnline();
  const after = useAfterDecision(session);
  const sendBack = useSendBackChangeSet(session.id);
  const [asking, setAsking] = useState(false);
  const [note, setNote] = useState("");
  const first = useRef<HTMLElement>(null);
  useFocusFirst(first, autoFocus);

  return (
    <Shell title={changeSet.force ? "Approve a push that overwrites the branch" : "Approve push"} offline={!online}>
      <p className="type-body-medium">
        Push {plural(changeSet.commits.length, "commit")} to {changeSet.repository}, branch {changeSet.branch}.
      </p>
      <p className="type-body-medium decision-block__numbers">
        {plural(changeSet.files.length, "file")} <span className="num">+{changeSet.additions}</span> <span className="num">-{changeSet.deletions}</span>
      </p>
      <div className="decision-block__actions">
        <Button variant="outlined" disabled={!online} disabledInteractive={!online} onClick={() => online && setAsking(true)}>
          Send back
        </Button>
        <Button ref={first} variant="filled" onClick={() => void navigate({ to: "/agents/$sessionId/review", params: { sessionId: session.id } })}>
          Review changes
        </Button>
      </div>
      <Dialog
        open={asking}
        onClose={() => setAsking(false)}
        title="Send back"
        actions={
          <>
            <Button variant="text" onClick={() => setAsking(false)}>
              Cancel
            </Button>
            <Button
              variant="filled"
              disabled={sendBack.isPending}
              onClick={() =>
                sendBack.mutate(
                  { headSha: changeSet.headSha, version: changeSet.version, note },
                  {
                    onSuccess: () => {
                      setAsking(false);
                      setNote("");
                      after("Sent back");
                      onDone();
                    },
                  },
                )
              }
            >
              Send back
            </Button>
          </>
        }
      >
        <div className="decision-dialog">
          <TextArea label="What should change?" rows={3} value={note} onChange={(e) => setNote(e.target.value)} helper="The agent works on it again. The comments you left on lines go with it." />
          {sendBack.isError && (
            <p className="type-body-medium" role="alert">
              {errorText(sendBack.error)}
            </p>
          )}
        </div>
      </Dialog>
    </Shell>
  );
}

function QuestionBlock({ session, item, autoFocus, onDone }: BlockProps & { item: QuestionItem }) {
  const online = useOnline();
  const after = useAfterDecision(session);
  const answer = useAnswerQuestion(session.id);
  const answering = useAnswering(session.id);
  const [picked, setPicked] = useState<Record<string, string[]>>({});
  const [typed, setTyped] = useState<Record<string, string>>({});
  const first = useRef<HTMLElement>(null);
  useFocusFirst(first, autoFocus);
  const only = item.questions.length === 1 ? item.questions[0]! : null;

  const send = (answers: AnswerInput[]) =>
    answer.mutate(
      { approvalId: item.approvalId, answers },
      {
        onSuccess: () => {
          after("Answered");
          onDone();
        },
      },
    );

  const valuesOf = (id: string) => [...(picked[id] ?? []), ...(typed[id]?.trim() ? [typed[id]!.trim()] : [])];
  const ready = item.questions.every((q) => valuesOf(q.id).length > 0);
  // The message field under the block is the one place for free text of a single question; the block has the options only
  const freeText = only === null;
  const optionsOnly = only !== null && only.options.length > 0;

  return (
    <Shell title={only ? "Answer a question" : "Answer questions"} offline={!online}>
      {item.questions.map((q) => (
        <div key={q.id} className="decision-block__question">
          <p className="type-body-medium">{q.question}</p>
          {q.options.length > 0 && (
            <div className="decision-block__options" role="group" aria-label="Options">
              {q.options.map((o, i) => (
                <FilterChip
                  key={o}
                  ref={i === 0 ? first : undefined}
                  selected={(picked[q.id] ?? []).includes(o)}
                  onSelectedChange={(on) => setPicked((p) => ({ ...p, [q.id]: on ? (q.multiple ? [...(p[q.id] ?? []), o] : [o]) : (p[q.id] ?? []).filter((x) => x !== o) }))}
                >
                  {o}
                </FilterChip>
              ))}
            </div>
          )}
          {freeText && <TextField label={q.options.length > 0 ? "Or write your own answer" : "Your answer"} value={typed[q.id] ?? ""} onChange={(e) => setTyped((t) => ({ ...t, [q.id]: e.target.value }))} />}
        </div>
      ))}
      {(optionsOnly || freeText) && (
        <div className="decision-block__actions">
          <Button
            variant="filled"
            disabled={!online || !ready || answering}
            disabledInteractive={!online || !ready}
            onClick={() => online && ready && send(item.questions.map((q) => ({ questionId: q.id, values: valuesOf(q.id) })))}
          >
            {only ? "Send answer" : "Send answers"}
          </Button>
        </div>
      )}
      {answer.isError && (
        <p className="type-body-medium decision-block__error" role="alert">
          {errorText(answer.error)}
        </p>
      )}
    </Shell>
  );
}

function ApprovalBlock({ session, item, autoFocus, onDone }: BlockProps & { item: ApprovalItem }) {
  const online = useOnline();
  const after = useAfterDecision(session);
  const decide = useDecideTool(session.id);
  const [reason, setReason] = useState("");
  const first = useRef<HTMLElement>(null);
  useFocusFirst(first, autoFocus);

  const send = (approved: boolean) =>
    decide.mutate(
      { approvalId: item.approvalId, approved, note: approved ? "" : reason.trim() },
      {
        onSuccess: () => {
          after(approved ? "Allowed" : "Refused");
          onDone();
        },
      },
    );

  return (
    <Shell title="Approve a tool call" offline={!online}>
      <p className="type-body-medium">{session.agent} wants to use {item.tools.map((t) => t.name).join(", ") || "a tool"}.</p>
      {item.tools.map((t) => (
        <CodeBlock key={t.id} label={`Arguments of ${t.name}`} text={inputText(t.args)} />
      ))}
      <TextField label="Reason, if you refuse" value={reason} onChange={(e) => setReason(e.target.value)} />
      <div className="decision-block__actions">
        <Button variant="tonal" disabled={!online} disabledInteractive={!online} onClick={() => online && send(false)}>
          Refuse
        </Button>
        <Button ref={first} variant="filled" disabled={!online} disabledInteractive={!online} onClick={() => online && send(true)}>
          Allow
        </Button>
      </div>
      {decide.isError && (
        <p className="type-body-medium decision-block__error" role="alert">
          {errorText(decide.error)}
        </p>
      )}
    </Shell>
  );
}

/** The decision that blocks the agent, above the message field. */
function ForgeBlock({ session, item, autoFocus }: BlockProps & { item: ForgeAttention }) {
  const navigate = useNavigate();
  const first = useRef<HTMLElement>(null);
  useFocusFirst(first, autoFocus);
  const what = item.action === "merge" ? `merge${item.number ? ` #${item.number}` : ""}` : "open a pull request";
  return (
    <Shell title={forgeLabel(item.action)} offline={false}>
      <p className="type-body-medium">
        {session.agent} wants to {what} in {item.repository}.
      </p>
      <div className="decision-block__actions">
        <Button ref={first} variant="filled" onClick={() => void navigate({ to: "/approvals/$id", params: { id: item.approvalId } })}>
          Review
        </Button>
      </div>
    </Shell>
  );
}

export function DecisionBlock({ pending, session, autoFocus, onDone }: { pending: Pending } & BlockProps) {
  switch (pending.kind) {
    case "push":
      return <PushBlock session={session} changeSet={pending.changeSet} autoFocus={autoFocus} onDone={onDone} />;
    case "question":
      return <QuestionBlock key={pending.item.id} session={session} item={pending.item} autoFocus={autoFocus} onDone={onDone} />;
    case "forge":
      return <ForgeBlock key={pending.item.id} session={session} item={pending.item} autoFocus={autoFocus} onDone={onDone} />;
    case "approval":
      return <ApprovalBlock key={pending.item.id} session={session} item={pending.item} autoFocus={autoFocus} onDone={onDone} />;
  }
}
