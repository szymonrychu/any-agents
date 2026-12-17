import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { useConfigKinds } from "@/api";
import type { ConfigObject } from "@/api";
import { Button, Isolate } from "@/ui";
import { capitalize } from "./model/path";
import { ago, kindById, objectPath, pluralize, safeHttpUrl, singular } from "./kinds";

/** The singular name of a kind id, "Model config", before the kinds are loaded the id itself. */
export function useKindLabel(): (id: string) => string {
  const kinds = useConfigKinds().data;
  return (id) => {
    const k = kindById(kinds, id);
    return k ? singular(k) : id;
  };
}

/** Static notices are not live regions: only needs-you and the result of an action are announced. */
export const NOTE = { role: "note" } as const;

/** One plain sentence from the conditions: the reason and the message of Ready, as the connector or kagent wrote them. */
export function statusSentence(o: Pick<ConfigObject, "readiness" | "conditions">): string {
  const ready = o.conditions.find((c) => c.type === "Ready");
  const head = o.readiness === "ready" ? "Ready." : o.readiness === "not_ready" ? "Not ready." : "Status unknown.";
  const detail = [ready?.reason, ready?.message].filter(Boolean);
  if (!ready || detail.length === 0) return head;
  const reason = ready.reason && ready.reason.toLowerCase() !== head.replace(/\.$/, "").toLowerCase() ? `${ready.reason}: ` : "";
  const text = capitalize(`${reason}${ready.message ?? ""}`.trim());
  return text ? `${head} ${/[.!?]$/.test(text) ? text : `${text}.`}` : head;
}

export function StatusLine({ object }: { object: ConfigObject }) {
  const [open, setOpen] = useState(false);
  const label = useKindLabel();
  const used = object.usedBy;
  const page = safeHttpUrl((object.object.status as { pageURL?: unknown } | undefined)?.pageURL);
  return (
    <div className="status">
      <p className="type-body-large status__line">
        {statusSentence(object)}{" "}
        {used.length === 0 ? "Nothing uses it." : <>Used by {pluralize(used.length, "object")}: </>}
        {used.map((u, i) => (
          <span key={`${u.kind}/${u.name}`}>
            {i > 0 && ", "}
            <Link to={objectPath(u.kind, u.namespace ?? object.namespace, u.name)} className="status__link" title={label(u.kind)}>
              <Isolate>{u.name}</Isolate>
            </Link>
          </span>
        ))}
        {used.length > 0 && "."}
      </p>
      {page && (
        <p className="type-body-medium">
          <a href={page} target="_blank" rel="noopener noreferrer">
            Open the page of this object
          </a>
        </p>
      )}
      {object.conditions.length > 0 && (
        <>
          <Button variant="text" size="small" className="pull" icon={open ? "expand_less" : "expand_more"} aria-expanded={open} aria-controls="conditions" onClick={() => setOpen(!open)}>
            Conditions ({object.conditions.length})
          </Button>
          <div id="conditions" hidden={!open}>
            {open && (
              <ul className="conditions">
                {object.conditions.map((c) => (
                  <li key={c.type} className="conditions__row">
                    <span className="type-label-large">{c.type}</span>
                    <span>{c.status === "True" ? "True" : c.status === "False" ? "False" : "Unknown"}</span>
                    <span className="type-body-small">
                      <Isolate>{c.reason}</Isolate>, {ago(c.lastTransitionTime)}
                    </span>
                    <span className="type-body-medium conditions__message"><Isolate>{c.message}</Isolate></span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </>
      )}
    </div>
  );
}

export interface ManagedLineProps {
  object: ConfigObject;
  onCopyAsNew: () => void;
  canCopy: boolean;
}

/** The three cases: git or Helm (read only), unknown (editable, warns before saving), console (nothing). */
export function ManagedLine({ object, onCopyAsNew, canCopy }: ManagedLineProps) {
  const m = object.managedBy;
  if (m.source === "console") return null;
  if (!m.writable) {
    return (
      <div className="managed-box" role="note">
        <p className="type-title-small managed-box__title">{m.source === "helm" ? "Installed by Helm: read only" : "Managed from git: read only"}</p>
        <p className="type-body-medium managed-box__text">Change it in git, or copy it to a new object you can edit here.</p>
        {(m.repository || m.path) && (
          <p className="managed-box__where">
            {m.repository && <span>{m.repository}</span>}
            {m.path && <span>{m.path}</span>}
          </p>
        )}
        <div className="managed-box__actions">
          {m.webUrl && (
            <Button variant="outlined" icon="open_in_new" href={m.webUrl} target="_blank" rel="noopener noreferrer">
              Open the file
            </Button>
          )}
          {canCopy && (
            <Button variant="tonal" onClick={onCopyAsNew}>
              Copy as new
            </Button>
          )}
        </div>
      </div>
    );
  }
  return (
    <p className="managed type-body-medium">
      {m.reason ?? "May be managed from git. The next deploy can undo an edit made here."}
    </p>
  );
}
