import { useConfigObject } from "@/api";
import { LoadProblem } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Link } from "@tanstack/react-router";
import { objectPath, pluralize } from "./kinds";
import { Skeleton } from "@/ui";

/** A Secret: its name and the names of its keys. The server never sends a value. */
export function SecretView({ namespace, name }: { namespace: string; name: string }) {
  const q = useConfigObject("secrets", namespace, name);
  if (q.isPending) return (<><PaneHeader title={name} subtitle="Secret" /><Skeleton className="editor-loading__a" /></>);
  if (q.isError) return (<><PaneHeader title={name} subtitle="Secret" /><div className="editor-problem"><LoadProblem what="This secret did not load" error={q.error} onRetry={() => void q.refetch()} works="The rest of Settings still works." /></div></>);
  const o = q.data;
  const keys = Array.isArray(o.object.keys) ? (o.object.keys as string[]) : [];
  const unreadable = o.conditions.find((c) => c.type === "Readable" && c.status === "False");
  return (
    <>
      <PaneHeader title={name} subtitle="Secret" />
      <div className="editor-problem">
        <p className="type-body-medium">Only the key names are shown. A value is never sent to this page.</p>
        {unreadable ? <p className="type-body-medium">{unreadable.message}</p> : <p className="type-body-medium">{pluralize(keys.length, "key")}.</p>}
        <ul className="type-body-medium">
          {keys.map((k) => (
            <li key={k}>
              <code>{k}</code>
            </li>
          ))}
        </ul>
        {o.usedBy.length > 0 && (
          <p className="type-body-medium">
            Used by{" "}
            {o.usedBy.map((u, i) => (
              <span key={`${u.kind}/${u.name}`}>
                {i > 0 && ", "}
                <Link to={objectPath(u.kind, u.namespace ?? namespace, u.name)}>{u.name}</Link>
              </span>
            ))}
            .
          </p>
        )}
      </div>
    </>
  );
}
