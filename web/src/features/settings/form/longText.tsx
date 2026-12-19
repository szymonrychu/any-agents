import { createContext, use, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Button } from "@/ui";
import { pathText } from "../model/path";
import type { Path } from "../model/path";
import { getAt, useForm } from "./context";

type Open = (path: Path, title: string) => void;
const Ctx = createContext<Open>(() => {});

export const useFullScreen = (): Open => use(Ctx);

/** Holds the full screen editor for long text. It is a native modal dialog: focus stays inside and Escape closes it. */
export function FullScreenTextHost({ children }: { children: ReactNode }) {
  const f = useForm();
  const [target, setTarget] = useState<{ path: Path; title: string } | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const area = useRef<HTMLTextAreaElement>(null);
  const opener = useRef<Element | null>(null);

  useEffect(() => {
    const d = dialog.current;
    if (!d) return;
    if (target && !d.open) {
      opener.current = document.activeElement;
      d.showModal();
      area.current?.focus();
    } else if (!target && d.open) d.close();
  }, [target]);

  const close = () => {
    setTarget(null);
    const o = opener.current;
    if (o instanceof HTMLElement) queueMicrotask(() => o.focus());
  };

  const value = target ? getAt(f.js, target.path) : "";
  const text = typeof value === "string" ? value : "";
  return (
    <Ctx value={(path, title) => setTarget({ path, title })}>
      {children}
      <dialog ref={dialog} className="fullscreen-text" aria-label={target ? `${target.title}, full screen` : "Full screen editor"} onCancel={(e) => { e.preventDefault(); close(); }}>
        {target && (
          <div className="fullscreen-text__frame">
            <div className="fullscreen-text__bar">
              <h2 className="type-title-large">{target.title}</h2>
              <Button variant="tonal" onClick={close}>
                Done
              </Button>
            </div>
            <textarea
              ref={area}
              className="fullscreen-text__area type-body-medium"
              aria-label={target.title}
              value={text}
              readOnly={f.readOnly}
              spellCheck
              onChange={(e) => f.ops.set(target.path, e.target.value, `f:${pathText(target.path)}`)}
            />
            <p className="fullscreen-text__count type-body-small">
              {text.length.toLocaleString("en")} characters, {text === "" ? 0 : text.split("\n").length} lines
            </p>
          </div>
        )}
      </dialog>
    </Ctx>
  );
}
