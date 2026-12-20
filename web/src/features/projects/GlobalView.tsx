import type { ReactNode } from "react";
import { useGlobalOverview } from "@/api";
import { stateWord } from "@/features/agents/lib/format";
import { Page } from "@/app/Page";
import { List, ListItem } from "@/ui";
import "./projects.css";

export function GlobalView({ alerts }: { alerts: ReactNode }) {
  const { data } = useGlobalOverview();
  const agents = data?.agents ?? [];
  const sessions = data?.sessions ?? [];
  return (
    <Page title="Global">
      {alerts}
      <section aria-labelledby="glb-agents" className="glb-section">
        <h2 id="glb-agents" className="type-title-large">
          Global agents
        </h2>
        {agents.length === 0 ? (
          <p className="type-body-medium">{data ? "No agent acts across projects." : "Loading."}</p>
        ) : (
          <List kind="static" label="Global agents">
            {agents.map((a) => (
              <ListItem key={`${a.namespace}/${a.name}`} supporting={a.ready ? a.description : a.reason}>
                {a.name}
              </ListItem>
            ))}
          </List>
        )}
      </section>
      <section aria-labelledby="glb-sessions" className="glb-section">
        <h2 id="glb-sessions" className="type-title-large">
          Their sessions
        </h2>
        {sessions.length === 0 ? (
          <p className="type-body-medium">{data ? "No sessions yet." : "Loading."}</p>
        ) : (
          <List kind="actions" label="Sessions of global agents">
            {sessions.map((s) => (
              <ListItem key={s.id} href={`/agents/${encodeURIComponent(s.id)}`} overline={stateWord(s.state)} supporting={`Bound to ${s.projectId}`}>
                {s.agent}
              </ListItem>
            ))}
          </List>
        )}
      </section>
      <section aria-labelledby="glb-matrix" className="glb-section">
        <h2 id="glb-matrix" className="type-title-large">
          Matrix
        </h2>
        <List kind="actions" label="Matrix">
          <ListItem href="/settings/matrix" supporting="Who may talk to the agents, and what waits for approval">
            Chats and requests
          </ListItem>
        </List>
      </section>
    </Page>
  );
}
