import { Outlet, useLocation, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { ListDetail } from "@/app/ListDetail";
import { PaneHeader } from "@/app/PaneHeader";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { useChildSelected } from "@/app/useChildSelected";
import { Button, Fab } from "@/ui";
import { AgentsList } from "./AgentsList";
import { ConnectionBanner, OFFLINE_REASON, useOnline } from "./Connection";
import { StartAgentDialog } from "./StartAgentDialog";
import "./agents.css";

export default function Agents() {
  const selected = useChildSelected("/agents");
  const { sessionId } = useParams({ strict: false });
  const fromDashboard = useLocation({ select: (l) => l.state.from === "dashboard" });
  const bp = useBreakpoint();
  const online = useOnline();
  const [startOpen, setStartOpen] = useState(false);
  const compact = !atLeast(bp, "medium");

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
            <Outlet />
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
