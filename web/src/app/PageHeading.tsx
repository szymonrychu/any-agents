import type { ReactNode, Ref } from "react";

export interface PageHeadingProps {
  children: ReactNode;
  id?: string;
  /** The type role. The dashboard sentence is a headline. */
  size?: "headline-large" | "headline-medium" | "headline-small" | "title-large";
  className?: string;
  ref?: Ref<HTMLHeadingElement>;
}

/** A free-standing h1 for screens whose heading is a sentence (the dashboard). Others use PaneHeader. */
export function PageHeading({ children, id, size = "headline-large", className, ref }: PageHeadingProps) {
  return (
    <h1 ref={ref} id={id} data-page-heading tabIndex={-1} className={[`type-${size}`, "page-heading", className].filter(Boolean).join(" ")}>
      {children}
    </h1>
  );
}
