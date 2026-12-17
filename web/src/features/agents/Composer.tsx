import { useEffect, useRef, useState } from "react";
import type { Session } from "@/api";
import { newIdempotencyKey, useAnswerQuestion, useAnswering, useSendMessage } from "@/api";
import { Button, IconButton, TextArea } from "@/ui";
import { OFFLINE_REASON, useOnline } from "./Connection";
import { useAfterDecision } from "./DecisionBlock";
import { deliveryHint } from "./lib/transcript";
import type { QuestionItem } from "./lib/transcript";
import { useDraft } from "./lib/useDraft";

/** Touch screens make a new line on Enter; keyboards send. Shift or Ctrl and Enter always do the other thing. */
export function enterSends(e: { key: string; shiftKey: boolean; ctrlKey: boolean; metaKey: boolean; isComposing?: boolean }, coarse: boolean): "send" | "newline" | null {
  if (e.key !== "Enter" || e.isComposing) return null;
  if (e.ctrlKey || e.metaKey) return "send";
  if (e.shiftKey) return "newline";
  return coarse ? "newline" : "send";
}

function grow(el: HTMLTextAreaElement | null) {
  if (!el) return;
  el.style.height = "auto";
  if (el.scrollHeight > 0) el.style.height = `${el.scrollHeight}px`;
}

/**
 * The message field: grows to 6 lines, says what will happen to the message, keeps what was typed.
 * While a question that takes free text is open, the same field is the answer field.
 */
export function Composer({ session, focusSignal, question, onAnswered, gone = false }: { session: Session; focusSignal: number; question?: QuestionItem | null; onAnswered?: () => void; gone?: boolean }) {
  const online = useOnline();
  const send = useSendMessage(session.id);
  const answer = useAnswerQuestion(session.id);
  const answering = useAnswering(session.id);
  const after = useAfterDecision(session);
  const q = question?.questions.length === 1 ? question.questions[0]! : null;
  const [draft, setDraft, clear] = useDraft(q ? `answer-${q.id}` : `message-${session.id}`);
  const key = useRef<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const el = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => grow(el.current), [draft]);
  // The parent counts up when focus should come here, for example after a decision was made.
  useEffect(() => {
    if (focusSignal > 0) el.current?.focus();
  }, [focusSignal]);

  const submit = () => {
    const text = draft.trim();
    if (!text || !online || gone || send.isPending || answering) return;
    setError(null);
    if (q) {
      answer.mutate(
        { approvalId: question!.approvalId, answers: [{ questionId: q.id, values: [text] }] },
        {
          onSuccess: () => {
            clear();
            after("Answered");
            onAnswered?.();
          },
          onError: (e) => setError(e.message),
        },
      );
      return;
    }
    key.current ??= newIdempotencyKey();
    send.mutate(
      { text, idempotencyKey: key.current },
      {
        onSuccess: () => {
          key.current = null;
          clear();
        },
        onError: (e) => setError(e.message),
      },
    );
  };

  const hint = gone ? "This agent no longer exists, so nothing can be sent. What you typed stays here so you can copy it." : online ? (q ? "Sends your answer to the question above." : deliveryHint(session.state)) : `${OFFLINE_REASON} What you type stays here. Send it when the connection is back.`;
  return (
    <form
      className="composer"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <div className="composer__field">
        <TextArea
          ref={el}
          label={q ? "Or write your own answer" : `Message ${session.agent}`}
          rows={1}
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value);
            if (key.current) key.current = null;
          }}
          onKeyDown={(e) => {
            const act = enterSends(e.nativeEvent, matchMedia("(pointer: coarse)").matches);
            if (act === "send") {
              e.preventDefault();
              submit();
            }
          }}
          onFocus={(e) => e.currentTarget.scrollIntoView({ block: "nearest" })}
          helper={error ?? hint}
          error={error ? error : undefined}
          enterKeyHint="enter"
          autoCapitalize="sentences"
          className="composer__input"
        />
        {q ? (
          <Button
            type="submit"
            variant={q.options.length === 0 ? "filled" : "tonal"}
            disabled={!draft.trim() || answering || !online || gone}
            disabledInteractive={!online}
            aria-describedby={online ? undefined : "composer-why"}
          >
            Answer
          </Button>
        ) : (
          <IconButton
            icon="send"
            label="Send message"
            variant="tonal"
            type="submit"
            disabled={!draft.trim() || send.isPending || !online || gone}
            disabledInteractive={!online}
            aria-describedby={online ? undefined : "composer-why"}
          />
        )}
      </div>
      {!online && (
        <span id="composer-why" className="visually-hidden">
          {OFFLINE_REASON}
        </span>
      )}
    </form>
  );
}
