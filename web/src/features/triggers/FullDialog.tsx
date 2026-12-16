import { useEffect, useId, useRef } from "react";
import type { ReactNode } from "react";
import { IconButton } from "@/ui";

export interface FullDialogProps {
  open: boolean;
  /** Called for the close button and for Escape. The parent decides whether to close (it may ask first). */
  onClose: () => void;
  title: string;
  /** Buttons for the footer: a text button and one filled button. */
  actions?: ReactNode;
  children: ReactNode;
}

/**
 * A modal that is a centred dialog on wide windows and the whole screen on compact ones. Hand-written on the native
 * <dialog> because the ui Dialog has no full screen form. The native element gives the focus trap, Escape and the
 * inert page. Its height follows the visual viewport so the keyboard does not cover the focused field.
 */
export function FullDialog({ open, onClose, title, actions, children }: FullDialogProps) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);

  useEffect(() => {
    const vv = window.visualViewport;
    const d = ref.current;
    if (!open || !vv || !d) return;
    const fit = () => {
      d.style.setProperty("--trg-vvh", `${vv.height}px`);
      d.style.setProperty("--trg-vvt", `${vv.offsetTop}px`);
      document.activeElement?.scrollIntoView({ block: "nearest" });
    };
    fit();
    vv.addEventListener("resize", fit);
    vv.addEventListener("scroll", fit);
    return () => {
      vv.removeEventListener("resize", fit);
      vv.removeEventListener("scroll", fit);
    };
  }, [open]);

  return (
    <dialog
      ref={ref}
      className="trg-dialog"
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      {open && (
        <>
          <header className="trg-dialog__head">
            <IconButton icon="close" label="Close" onClick={onClose} />
            <h2 id={titleId} className="type-title-large">
              {title}
            </h2>
          </header>
          <div className="trg-dialog__body">{children}</div>
          {actions && <footer className="trg-dialog__foot">{actions}</footer>}
        </>
      )}
    </dialog>
  );
}
