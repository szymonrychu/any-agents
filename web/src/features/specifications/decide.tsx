import { useLayoutEffect, useRef, useState } from "react";
import type { ComponentProps } from "react";
import { useDecideSpec } from "@/api";
import type { SpecDecideInput, SpecDecision } from "@/api";
import { Button, Dialog, Isolate, TextArea, TextField } from "@/ui";
import "./specifications.css";

const nativeGrow = typeof CSS !== "undefined" && CSS.supports("field-sizing", "content");

function GrowingNote({ value, ...rest }: Omit<ComponentProps<typeof TextArea>, "ref">) {
  const ref = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (nativeGrow || !el) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight}px`;
  }, [value]);
  return <TextArea ref={ref} value={value} {...rest} />;
}

export function Decide({ decision, onAnswered }: { decision: SpecDecision; onAnswered?: () => void }) {
  const [note, setNote] = useState("");
  const [other, setOther] = useState("");
  const [asking, setAsking] = useState(false);
  const [ask, setAsk] = useState("");
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState("");
  const decide = useDecideSpec();
  const send = (input: SpecDecideInput) => (onAnswered ? decide.mutate(input, { onSuccess: onAnswered }) : decide.mutate(input));
  const expand = () => {
    setDraft(note);
    setEditing(true);
  };
  const done = () => {
    setNote(draft);
    setEditing(false);
  };
  return (
    <div className="spc-decision">
      {decision.infoRequest && (
        <p className="type-body-medium">
          <span className="spc-badge">More info asked</span> <Isolate>{decision.infoRequest}</Isolate>
        </p>
      )}
      <GrowingNote className="spc-note" label={`Note for decision ${decision.id}`} value={note} maxLength={8000} onChange={(e) => setNote(e.target.value)} />
      <div className="spc-actions">
        <Button variant="text" onClick={expand}>
          Expand
        </Button>
      </div>
      <div className="spc-actions">
        {decision.options.map((o, i) => (
          <Button key={o} variant={i === decision.recommended ? "filled" : "outlined"} onClick={() => send({ id: decision.id, chosen: i, note: note.trim() })} disabled={decide.isPending}>
            {`Choose ${o}`}
          </Button>
        ))}
      </div>
      <div className="spc-actions">
        <TextField label={`Other answer for decision ${decision.id}`} value={other} maxLength={2000} onChange={(e) => setOther(e.target.value)} />
        <Button variant="outlined" onClick={() => send({ id: decision.id, answer: other.trim(), note: note.trim() })} disabled={decide.isPending || other.trim() === ""}>
          Answer
        </Button>
      </div>
      <div className="spc-actions">
        {asking ? (
          <>
            <GrowingNote className="spc-note" label="What do you need to know?" value={ask} maxLength={2000} onChange={(e) => setAsk(e.target.value)} />
            <Button onClick={() => send({ id: decision.id, ask: ask.trim() })} disabled={decide.isPending || ask.trim() === ""}>
              Send
            </Button>
          </>
        ) : (
          <Button variant="text" onClick={() => setAsking(true)}>
            Ask for more info
          </Button>
        )}
      </div>
      <Dialog
        open={editing}
        onClose={() => setEditing(false)}
        title="Edit note"
        actions={
          <>
            <Button variant="text" onClick={() => setEditing(false)}>
              Cancel
            </Button>
            <Button variant="text" onClick={done}>
              Done
            </Button>
          </>
        }
      >
        <TextArea className="spc-note-editor" label="Note editor" rows={14} value={draft} maxLength={8000} onChange={(e) => setDraft(e.target.value)} />
      </Dialog>
      {decide.error && <p role="alert" className="type-body-medium">{decide.error.message}</p>}
    </div>
  );
}

export const answerLine = (d: SpecDecision) =>
  d.state === "retired" ? "Replaced or withdrawn" : `${d.answer ? `Answered: ${d.answer}` : `Chosen: ${d.options[d.chosen] ?? d.chosen}`}${d.note ? `, ${d.note}` : ""}`;
