import { useState } from "react";
import { Button, IconButton, TextArea } from "@/ui";
import { Sheet } from "./Sheet";
import { plural, targetTitle } from "./model";
import type { DiffComment } from "./diff";

export interface SendBackSheetProps {
  comments: DiffComment[];
  busy: boolean;
  error: string | null;
  onSend: (note: string) => void;
  onCancel: () => void;
  onEdit: (id: string, body: string) => void;
  onDelete: (id: string) => void;
  /** Another decision than a push: the verb of the button and the sheet, and whether the note may stay empty. */
  words?: { title: string; busy: string; noteOptional: boolean };
}

/** The comments that will go back and one note. It needs at least a note or a comment. */
export function SendBackSheet({ comments, busy, error, onSend, onCancel, onEdit, onDelete, words }: SendBackSheetProps) {
  const [note, setNote] = useState("");
  const [editing, setEditing] = useState<{ id: string; body: string } | null>(null);
  const title = words?.title ?? "Send back";
  const ready = words?.noteOptional || note.trim() !== "" || comments.length > 0;
  return (
    <Sheet title={title} modal onClose={() => !busy && onCancel()}>
      <form
        className="review-sendback"
        onSubmit={(e) => {
          e.preventDefault();
          if (ready && !busy) onSend(note.trim());
        }}
      >
        <h2 className="type-title-large review-sendback__title">{title}</h2>
        {comments.length > 0 ? (
          <ul className="review-sendback__list" aria-label={plural(comments.length, "comment")}>
            {comments.map((c) => (
              <li key={c.id} className="review-sendback__item">
                {editing?.id === c.id ? (
                  <div className="review-sendback__edit">
                    <TextArea label="Comment" rows={2} value={editing.body} onChange={(e) => setEditing({ id: c.id, body: e.target.value })} />
                    <div className="review-composer__actions">
                      <Button variant="text" onClick={() => setEditing(null)}>
                        Cancel
                      </Button>
                      <Button
                        variant="tonal"
                        disabled={editing.body.trim() === ""}
                        onClick={() => {
                          onEdit(c.id, editing.body.trim());
                          setEditing(null);
                        }}
                      >
                        Save comment
                      </Button>
                    </div>
                  </div>
                ) : (
                  <>
                    <div className="review-sendback__text">
                      <p className="type-label-medium review-sendback__where">
                        {c.path}, {targetTitle(c)}
                        {c.outdated ? ", the line changed" : ""}
                      </p>
                      <p className="type-body-medium">{c.body}</p>
                    </div>
                    <IconButton icon="edit" label={`Edit comment on ${c.path}, ${targetTitle(c)}`} onClick={() => setEditing({ id: c.id, body: c.body })} />
                    <IconButton icon="delete" label={`Delete comment on ${c.path}, ${targetTitle(c)}`} onClick={() => onDelete(c.id)} />
                  </>
                )}
              </li>
            ))}
          </ul>
        ) : (
          <p className="type-body-medium review-sendback__none">{words?.noteOptional ? "No comments on lines. A note for the agent is optional." : "No comments on lines. Write a note for the agent."}</p>
        )}
        <TextArea label="Note to the agent" rows={3} value={note} onChange={(e) => setNote(e.target.value)} helper={ready ? undefined : "A note or at least one comment is needed."} error={error ?? undefined} />
        <div className="review-composer__actions">
          <Button variant="text" onClick={onCancel} disabled={busy}>
            Cancel
          </Button>
          <Button variant="filled" type="submit" disabled={!ready || busy}>
            {busy ? (words?.busy ?? "Sending back") : title}
          </Button>
        </div>
      </form>
    </Sheet>
  );
}
