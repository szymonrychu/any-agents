import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { useShellView } from "./shellContext";

/**
 * Compact and medium: a sentence that is the h1 of its screen moves into the top app bar, in title size, once it has
 * scrolled out of view. Give `ref` to the h1 and render `bar` next to it. The bar copy is decoration (aria-hidden), so
 * there stays one h1.
 */
export function useSentenceInBar(sentence: ReactNode) {
  const ref = useRef<HTMLHeadingElement>(null);
  const [inView, setInView] = useState(true);
  const { barMode, titleEl } = useShellView();
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver((entries) => {
      const last = entries[entries.length - 1];
      if (last) setInView(last.isIntersecting);
    });
    io.observe(el);
    return () => io.disconnect();
  }, []);
  const bar =
    barMode && !inView && titleEl
      ? createPortal(
          <div className="pane-header__text" data-testid="bar-sentence" aria-hidden="true">
            <span className="type-title-large pane-header__title">{sentence}</span>
          </div>,
          titleEl,
        )
      : null;
  return { ref, bar };
}
