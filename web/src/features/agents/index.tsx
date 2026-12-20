import { Outlet, useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { ListDetail } from "@/app/ListDetail";
import { PaneHeader } from "@/app/PaneHeader";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { useChildSelected } from "@/app/useChildSelected";
import { Button, Fab } from "@/ui";
import { ActiveTabs } from "./ActiveTabs";
import { AgentsList } from "./AgentsList";
import { ConnectionBanner, OFFLINE_REASON, useOnline } from "./Connection";
import { StartAgentDialog } from "./StartAgentDialog";
import { useActiveTabs } from "./lib/useAgentRoots";
import "./agents.css";

export default function Agents() {
  const selected = useChildSelected("/agents");
  const { sessionId } = useParams({ strict: false });
  const fromDashboard = useLocation({ select: (l) => l.state.from === "dashboard" });
  const bp = useBreakpoint();
  const online = useOnline();
  const [startOpen, setStartOpen] = useState(false);
  const compact = !atLeast(bp, "medium");

  const tabs = useActiveTabs(sessionId ?? null);
  const navigate = useNavigate();
  const openSession = (id: string) => void navigate({ to: "/agents/$sessionId", params: { sessionId: id }, search: (prev) => (prev.agent ? { agent: prev.agent } : {}) });
  const hasTab = tabs.some((s) => s.id === sessionId);

  const start = () => setStartOpen(true);
  return (
    <>
      <ListDetail
        hasSelection={selected}
        backTo={fromDashboard ? "/" : "/agents"}
        backLabel={fromDashboard ? "Back to the dashboard" : "Back to the list"}
        listLabel="Agents list"
        placeholder={<p className="type-body-medium">Pick an agent to follow it.</p>}
        detail={
          <>
            <ConnectionBanner />
            <ActiveTabs sessions={tabs} selectedId={sessionId ?? null} onSelect={openSession} />
            <div
              className="agents-detail"
              role={hasTab ? "tabpanel" : undefined}
              id={hasTab ? `panel-agent-${sessionId}` : undefined}
              aria-labelledby={hasTab ? `tab-agent-${sessionId}` : undefined}
            >
              <Outlet />
            </div>
          </>
        }
        list={
          <div className="agents-list-pane">
            <PaneHeader
              title="Agents"
              actions={
                !compact ? (
                  <>
                    <Button variant="filled" icon="add" disabled={!online} disabledInteractive={!online} aria-describedby={online ? undefined : "agents-start-why"} onClick={online ? start : undefined}>
                      Start an agent
                    </Button>
                    {!online && (
                      <span id="agents-start-why" className="visually-hidden">
                        {OFFLINE_REASON}
                      </span>
                    )}
                  </>
                ) : undefined
              }
            />
            {!selected && <ConnectionBanner />}
            <AgentsList selectedId={sessionId ?? null} onStart={start} />
          </div>
        }
      />
      {compact && !selected && <Fab icon="add" label="Start an agent" className="agents-fab" disabled={!online} onClick={start} />}
      <StartAgentDialog open={startOpen} onClose={() => setStartOpen(false)} />
    </>
  );
}
