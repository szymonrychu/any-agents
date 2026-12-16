import { useEffect, useRef } from "react";
import { Button, TextArea } from "@/ui";
import { targetTitle } from "./model";
import type { LineRef } from "./diff";

export interface ComposerProps {
  target: LineRef;
  /** The code on the lines, as text, for quoting. */
  quote: string[];
  body: string;
  onBody: (v: string) => void;
  editing: boolean;
  busy: boolean;
  error: string | null;
  onSave: () => void;
  onCancel: () => void;
  /** In a sheet the save button is the one filled button on screen; in place it is tonal. */
  variant: "sheet" | "inline";
  /** Also shown above the text: the file. */
  heading: string;
}

const QUOTE_LINES = 3;

export function Composer({ target, quote, body, onBody, editing, busy, error, onSave, onCancel, variant, heading }: ComposerProps) {
  const area = useRef<HTMLTextAreaElement>(null);
  // The widget may be placed by the diff a frame after it mounts, so focus once it is in the page.
  useEffect(() => {
    const id = requestAnimationFrame(() => area.current?.focus({ preventScroll: true }));
    return () => cancelAnimationFrame(id);
  }, []);
  const shown = quote.slice(0, QUOTE_LINES);
  const more = quote.length - shown.length;
  const empty = body.trim() === "";
  return (
    <form
      className="review-composer"
      data-variant={variant}
      aria-label={`${editing ? "Edit comment" : "Comment"} on ${targetTitle(target)}`}
      onSubmit={(e) => {
        e.preventDefault();
        if (!empty && !busy) onSave();
      }}
    >
      <p className="review-composer__where type-label-large">
        {heading}, {targetTitle(target)}
      </p>
      {shown.length > 0 && (
        <pre className="review-composer__quote type-body-small" aria-label="Quoted code">
          {shown.join("\n")}
          {more > 0 ? `\nand ${more} more ${more === 1 ? "line" : "lines"}` : ""}
        </pre>
      )}
      <TextArea
        ref={area}
        label="Comment"
        rows={3}
        value={body}
        onChange={(e) => onBody(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !empty && !busy) {
            e.preventDefault();
            onSave();
          }
          if (e.key === "Escape") {
            e.stopPropagation();
            onCancel();
          }
        }}
        error={error ?? undefined}
      />
      <div className="review-composer__actions">
        <Button variant="text" onClick={onCancel} disabled={busy}>
          Cancel
        </Button>
        <Button variant={variant === "sheet" ? "filled" : "tonal"} type="submit" disabled={empty || busy}>
          {busy ? "Saving" : editing ? "Save comment" : "Add comment"}
        </Button>
      </div>
    </form>
  );
}
