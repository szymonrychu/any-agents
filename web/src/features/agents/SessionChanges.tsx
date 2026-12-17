import { useNavigate } from "@tanstack/react-router";
import type { ChangeSet, Session } from "@/api";
import { isApiError } from "@/api";
import { Button } from "@/ui";
import { StateMessage, describeError } from "./StateMessage";
import { plural } from "./lib/format";

const STATUS: Record<string, string> = {
  added: "Added",
  modified: "Changed",
  deleted: "Deleted",
  renamed: "Renamed",
};

/** The files an agent changed, with plus and minus, and the way to the review. The diff itself is the review's. */
export function ChangesPanel({
  session,
  changeSet,
  pending = [],
  error,
  onRetry,
  heading,
}: {
  session: Session;
  changeSet: ChangeSet | null;
  pending?: ChangeSet[];
  error: Error | null;
  onRetry: () => void;
  heading?: boolean;
}) {
  const navigate = useNavigate();
  // A session waits with one change per branch: each is reviewed on its own
  const list = pending.length > 0 ? pending : changeSet ? [changeSet] : [];
  if (list.length === 0) {
    const none = !error || (isApiError(error) && error.code === "not_found");
    return (
      <div className="changes">
        {heading && <h2 className="type-title-medium">Changes</h2>}
        {none ? (
          <p className="type-body-medium changes__none">
            This agent has not changed anything yet.
          </p>
        ) : (
          <StateMessage
            title="The changes could not be loaded"
            role="alert"
            action={{ label: "Try again", onClick: onRetry }}
            details={describeError(error).details}
          >
            {describeError(error).message}
          </StateMessage>
        )}
      </div>
    );
  }
  return (
    <div className="changes">
      {heading && <h2 className="type-title-medium">Changes</h2>}
      {list.map((c) => (
        <div key={c.id} className="changes__one">
          <p className="type-body-medium">
            {plural(c.files.length, "file")}{" "}
            <span className="num num--add">+{c.additions}</span>{" "}
            <span className="num num--del">-{c.deletions}</span>
            {", "}
            {c.repository}, branch {c.branch}
          </p>
          <ul className="changes__files">
            {c.files.map((f) => (
              <li key={f.path} className="changes__file">
                <span className="changes__path type-body-small">{f.path}</span>
                <span className="changes__meta type-label-medium">
                  {STATUS[f.status] ?? "Changed"}
                  {f.binary ? ", binary" : ""}
                  {!f.binary && (
                    <>
                      {" "}
                      <span className="num num--add">+{f.additions}</span>{" "}
                      <span className="num num--del">-{f.deletions}</span>
                    </>
                  )}
                </span>
              </li>
            ))}
          </ul>
          <div>
            <Button
              variant="tonal"
              onClick={() =>
                void navigate({
                  to: "/agents/$sessionId/review",
                  params: { sessionId: session.id },
                  search: list.length > 1 ? { change: c.id } : {},
                })
              }
            >
              Review changes
            </Button>
          </div>
        </div>
      ))}
    </div>
  );
}
