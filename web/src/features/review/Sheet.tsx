import { useEffect, useRef } from "react";
import type { ReactNode } from "react";
import { useKeyboardInset } from "./viewport";

export interface SheetProps {
  title: string;
  onClose: () => void;
  /** A modal sheet blocks the page. A non-modal one leaves it usable, so a second tap on a line number can extend a range. */
  modal?: boolean;
  children: ReactNode;
}

/** Bottom sheet on a native dialog. It sits above the on-screen keyboard and reports its height for scroll padding. */
export function Sheet({ title, onClose, modal = false, children }: SheetProps) {
  const ref = useRef<HTMLDialogElement>(null);
  useKeyboardInset(true);

  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (!d.open) {
      if (modal) d.showModal();
      else d.show();
    }
    const root = document.documentElement;
    let frame = 0;
    const ro = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => root.style.setProperty("--review-sheet-h", `${d.offsetHeight}px`));
    });
    ro.observe(d);
    root.style.setProperty("--review-sheet-h", `${d.offsetHeight}px`);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
      root.style.removeProperty("--review-sheet-h");
      if (d.open) d.close();
    };
  }, [modal]);

  return (
    <dialog
      ref={ref}
      className="review-sheet"
      data-modal={modal ? "" : undefined}
      aria-label={title}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.preventDefault();
          onClose();
        }
      }}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      <div className="review-sheet__handle" aria-hidden="true" />
      <div className="review-sheet__body">{children}</div>
    </dialog>
  );
}
