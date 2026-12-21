import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import type { Session } from "@/api";
import { useSessions } from "@/api";
import { startedByText } from "./lib/format";

function startedBy(session: Session, parentTitle: string | undefined): ReactNode {
  const { trigger } = session;
  if (session.parentId) {
    return (
      <Link to="/agents/$sessionId" params={{ sessionId: session.parentId }}>
        {parentTitle ?? "its parent"}
      </Link>
    );
  }
  if (trigger?.ref.startsWith("sdd:")) {
    const spec = trigger.ref.slice(4);
    return (
      <Link to="/specifications/$spec" params={{ spec }}>
        {spec}
      </Link>
    );
  }
  if (trigger?.source === "webhook" && trigger.ref) {
    const name = trigger.ref.split("/")[0]!;
    return (
      <Link to="/webhooks/$name" params={{ name }}>
        {name}
      </Link>
    );
  }
  if (trigger?.source === "schedule" && trigger.ref) {
    return (
      <Link to="/schedules/$name" params={{ name: trigger.ref }}>
        {trigger.ref}
      </Link>
    );
  }
  return startedByText(session.startedBy);
}

export function SessionTrigger({ session }: { session: Session }) {
  const all = useSessions();
  const parentTitle = all.data?.find((s) => s.id === session.parentId)?.title;
  const rooms = session.rooms ?? [];
  return (
    <p className="type-body-medium session__trigger">
      Started by {startedBy(session, parentTitle)}
      {rooms.length > 0 && (
        <>
          . In {rooms.length === 1 ? "room" : "rooms"}{" "}
          {rooms.map((r, i) => (
            <span key={r.name}>
              {i > 0 && ", "}
              <Link to="/messages/$channel" params={{ channel: r.name }}>
                {r.name}
              </Link>
            </span>
          ))}
        </>
      )}
    </p>
  );
}
