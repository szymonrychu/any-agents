import { IconButton, Isolate } from "@/ui";
import type { DiffComment } from "./types";

export interface CommentCardProps {
  comment: DiffComment;
  onEdit?: (c: DiffComment) => void;
  onDelete?: (c: DiffComment) => void;
  /** Show the line it belongs to, for comments that are not under their line. */
  showLine?: boolean;
}

/** One comment, in place under its line. Edit and delete exist only before it is sent. */
export function CommentCard({ comment, onEdit, onDelete, showLine }: CommentCardProps) {
  const range = comment.startLine && comment.startLine !== comment.line ? `lines ${comment.startLine} to ${comment.line}` : `line ${comment.line}`;
  return (
    <article className="diff-comment" aria-label={`Comment on ${range}`} data-comment-id={comment.id} data-outdated={comment.outdated ? "" : undefined}>
      <div className="diff-comment__main">
        <p className="diff-comment__meta type-label-medium">
          <Isolate>{comment.author ?? "You"}</Isolate>
          {showLine ? `, ${comment.side === "old" ? "old" : "new"} ${range}` : comment.startLine ? `, ${range}` : ""}
        </p>
        <p className="diff-comment__body type-body-medium"><Isolate>{comment.body}</Isolate></p>
        {comment.outdated && <p className="diff-comment__note type-label-medium">This line changed in the new version</p>}
      </div>
      {(onEdit || onDelete) && (
        <div className="diff-comment__actions">
          {onEdit && <IconButton icon="edit" label={`Edit comment on ${range}`} onClick={() => onEdit(comment)} />}
          {onDelete && <IconButton icon="delete" label={`Delete comment on ${range}`} onClick={() => onDelete(comment)} />}
        </div>
      )}
    </article>
  );
}
