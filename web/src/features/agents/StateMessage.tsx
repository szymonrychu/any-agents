import type { ReactNode } from "react";
import { isApiError } from "@/api";
import { Button } from "@/ui";
import "./StateMessage.css";

export interface StateMessageProps {
  title: string;
  children?: ReactNode;
  /** One action, usually "Try again" or "Start an agent". */
  action?: { label: string; onClick: () => void; filled?: boolean };
  /** Technical text, folded. */
  details?: string;
  role?: "alert" | "status";
}

/** Empty and error states: what this is, what to do, technical text folded. */
export function StateMessage({ title, children, action, details, role }: StateMessageProps) {
  return (
    <div className="state-message" role={role}>
      <h2 className="type-title-large">{title}</h2>
      {children && <p className="type-body-medium">{children}</p>}
      {action && (
        <div>
          <Button variant={action.filled ? "filled" : "tonal"} onClick={action.onClick}>
            {action.label}
          </Button>
        </div>
      )}
      {details && (
        <details className="state-message__details">
          <summary className="type-label-large">Technical details</summary>
          <pre className="type-body-small">{details}</pre>
        </details>
      )}
    </div>
  );
}

/** The failure text of a query, for a person and for the folded details. */
export function describeError(e: unknown): { message: string; details: string } {
  if (isApiError(e)) return { message: e.message, details: [e.code, e.detail].filter(Boolean).join(": ") };
  if (e instanceof Error) return { message: "Something went wrong.", details: `${e.name}: ${e.message}` };
  return { message: "Something went wrong.", details: String(e) };
}
