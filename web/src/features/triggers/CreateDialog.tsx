import { useState } from "react";
import type { ReactNode } from "react";
import { Banner, Button, Dialog } from "@/ui";
import { FullDialog } from "./FullDialog";

export interface CreateDialogFrameProps {
  title: string;
  submitLabel: string;
  /** Something was typed: closing asks once. */
  dirty: boolean;
  busy: boolean;
  /** The error of the last try, in plain words. */
  error: string | null;
  onSubmit: () => void;
  onClose: () => void;
  children: ReactNode;
}

/** The create flow of both screens: a dialog, the whole screen on compact. Closing with something typed asks once. */
export function CreateDialogFrame({ title, submitLabel, dirty, busy, error, onSubmit, onClose, children }: CreateDialogFrameProps) {
  const [asking, setAsking] = useState(false);
  const close = () => (dirty && !busy ? setAsking(true) : onClose());
  return (
    <>
      <FullDialog
        open
        onClose={close}
        title={title}
        actions={
          <>
            <Button variant="text" onClick={close} disabled={busy}>
              Cancel
            </Button>
            <Button variant="filled" onClick={onSubmit} disabled={busy}>
              {busy ? "Creating" : submitLabel}
            </Button>
          </>
        }
      >
        <form
          className="trg-form"
          onSubmit={(e) => {
            e.preventDefault();
            onSubmit();
          }}
          noValidate
        >
          {error && (
            <Banner tone="error" className="trg-banner" title="Could not create it">
              {error}
            </Banner>
          )}
          {children}
        </form>
      </FullDialog>
      <Dialog
        open={asking}
        alert
        title="Discard what you typed?"
        onClose={() => setAsking(false)}
        actions={
          <>
            <Button variant="text" onClick={() => setAsking(false)}>
              Keep typing
            </Button>
            <Button
              variant="filled"
              onClick={() => {
                setAsking(false);
                onClose();
              }}
            >
              Discard
            </Button>
          </>
        }
      >
        <p className="type-body-medium">Nothing has been created yet.</p>
      </Dialog>
    </>
  );
}
