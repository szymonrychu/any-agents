import { useCallback, useEffect, useId, useRef, useState } from "react";
import { useBreakpoint } from "@/app/breakpoints";
import { Button, TextArea } from "@/ui";
import { FullDialog } from "./FullDialog";
import type { Variable } from "@/api";
import { insertAt, unknownVariables } from "./format";

export interface PromptFieldProps {
  value: string;
  onChange: (value: string) => void;
  /** Variables the trigger can fill in. Shown as buttons; others used in the prompt are marked. */
  variables: readonly Variable[];
  /** Said under the variables, for example where they come from. */
  variablesHelp?: string;
  error?: string;
  label?: string;
  /** The section already has the title "Prompt": the field keeps it as its accessible name only. */
  hideLabel?: boolean;
  disabled?: boolean;
}

/** Grows with its text, and again when its width changes (the text wraps differently) or it is first laid out. */
function useGrow(value: string) {
  const ref = useRef<HTMLTextAreaElement>(null);
  const fit = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    if (el.scrollHeight > 0) el.style.height = `${el.scrollHeight + 2}px`;
  }, []);
  useEffect(fit, [value, fit]);
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    let width = el.clientWidth;
    let frame = 0;
    const ro = new ResizeObserver(() => {
      if (el.clientWidth !== width || el.style.height === "auto" || el.offsetHeight < 8) {
        width = el.clientWidth;
        // Fitting inside the callback would resize what is observed in the same frame (a "loop" error in Safari).
        cancelAnimationFrame(frame);
        frame = requestAnimationFrame(fit);
      }
    });
    ro.observe(el);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  }, [fit]);
  return ref;
}

interface EditorProps extends PromptFieldProps {
  fill?: boolean;
}

function Editor({ value, onChange, variables, variablesHelp, error, label = "Prompt", hideLabel, disabled, fill }: EditorProps) {
  const grow = useGrow(value);
  const helpId = useId();
  const unknown = unknownVariables(value, variables.map((v) => v.name));

  const insert = (name: string) => {
    const el = grow.current;
    if (!el) return;
    const start = el.selectionStart ?? value.length;
    const end = el.selectionEnd ?? start;
    const next = insertAt(value, start, end, `{{.${name}}}`);
    onChange(next.text);
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(next.cursor, next.cursor);
    });
  };

  return (
    <div className={`trg-prompt${fill ? " trg-prompt--fill" : ""}`}>
      <TextArea
        ref={grow}
        label={hideLabel ? "" : label}
        aria-label={hideLabel ? label : undefined}
        value={value}
        rows={fill ? 8 : 4}
        error={error}
        disabled={disabled}
        aria-describedby={helpId}
        onChange={(e) => onChange(e.target.value)}
      />
      <div id={helpId} className="trg-prompt__vars">
        {variables.length > 0 ? (
          <>
            <p className="type-label-large trg-muted" id={`${helpId}-label`}>
              Variables {variablesHelp ? <span className="type-body-small">{variablesHelp}</span> : null}
            </p>
            <div className="trg-prompt__buttons" role="group" aria-labelledby={`${helpId}-label`}>
              {variables.map((v) => (
                <Button
                  key={v.name}
                  variant="outlined"
                  size="small"
                  disabled={disabled}
                  aria-label={`Insert variable ${v.name}${v.description ? `: ${v.description}` : ""}`}
                  onClick={() => insert(v.name)}
                >
                  {`{{.${v.name}}}`}
                </Button>
              ))}
            </div>
          </>
        ) : (
          <p className="type-body-small trg-muted">{variablesHelp ?? "No variables to insert."}</p>
        )}
        {unknown.length > 0 && (
          <p className="type-body-small trg-unknown" data-testid="unknown-variables">
            Not available here, so they stay as text: {unknown.map((u) => `{{.${u}}}`).join(", ")}
          </p>
        )}
      </div>
    </div>
  );
}

/**
 * The prompt: a growing text area, the variables under it as buttons that insert at the cursor, unknown variables
 * marked, and full screen editing for phones.
 */
export function PromptField(props: PromptFieldProps) {
  const [full, setFull] = useState(false);
  const compact = useBreakpoint() === "compact";
  return (
    <div className="trg-prompt-wrap">
      <Editor {...props} />
      {compact && (
        <div className="trg-prompt__full">
          <Button variant="text" size="small" onClick={() => setFull(true)} disabled={props.disabled}>
            Edit full screen
          </Button>
        </div>
      )}
      <FullDialog
        open={full}
        onClose={() => setFull(false)}
        title={props.label ?? "Prompt"}
        actions={
          <Button variant="filled" onClick={() => setFull(false)}>
            Done
          </Button>
        }
      >
        <Editor {...props} fill label={`${props.label ?? "Prompt"} (full screen)`} />
      </FullDialog>
    </div>
  );
}
