import { useNavigate } from "@tanstack/react-router";
import type { TriggerRun } from "@/api";
import { Icon, List, ListItem, StateShape } from "@/ui";
import { ago, runShape, runWord } from "./format";
import { ErrorState } from "./States";

export interface RunsListProps {
  runs: TriggerRun[] | undefined;
  loading: boolean;
  error: unknown;
  onRetry: () => void;
  now: number;
}

/** Recent runs of one trigger, newest first. A run that started a session links to it. */
export function RunsList({ runs, loading, error, onRetry, now }: RunsListProps) {
  const navigate = useNavigate();
  if (error && !runs) return <ErrorState what="The recent runs did not load" error={error} onRetry={onRetry} />;
  if (loading && !runs) return <p className="type-body-medium trg-muted">Loading the recent runs.</p>;
  if (!runs || runs.length === 0) return <p className="type-body-large trg-muted">No runs yet.</p>;
  return (
    <List kind="actions" label="Recent runs" className="trg-runs">
      {runs.slice(0, 10).map((r) => {
        const to = r.sessionId ? `/agents/${r.sessionId}` : undefined;
        const title = `${capital(runWord(r.state))}, ${ago(r.at, now)}`;
        const supporting = r.message ?? (r.sessionId ? "Started a session." : "No session was started.");
        return (
          <ListItem
            key={r.id}
            leading={<StateShape state={runShape(r.state)} decorative />}
            href={to}
            onClick={
              to
                ? (e) => {
                    e.preventDefault();
                    void navigate({ to });
                  }
                : undefined
            }
            supporting={supporting}
            trailing={r.sessionId ? <Icon name="chevron_right" /> : undefined}
            aria-label={r.sessionId ? `${title}. Open the session.` : title}
            data-testid="run-row"
          >
            {title}
          </ListItem>
        );
      })}
    </List>
  );
}

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
