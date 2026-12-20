import { Outlet, useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useRef, useState } from "react";
import type { Session } from "@/api";
import { ListDetail } from "@/app/ListDetail";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { useChildSelected } from "@/app/useChildSelected";
import { Fab } from "@/ui";
import { ActiveTabs } from "./ActiveTabs";
import { AgentsList } from "./AgentsList";
import { ConnectionBanner, useOnline } from "./Connection";
import { Landing } from "./Landing";
import { StartAgentDialog } from "./StartAgentDialog";
import { useActiveTabs } from "./lib/useAgentRoots";
import { useSwipe } from "./lib/useSwipe";
import "./agents.css";

interface DetailPanelProps {
  tabs: readonly Session[];
  sessionId: string | null;
  swipe: boolean;
  onOpen: (id: string) => void;
}

function DetailPanel({ tabs, sessionId, swipe, onOpen }: DetailPanelProps) {
  const ref = useRef<HTMLDivElement>(null);
  const at = tabs.findIndex((s) => s.id === sessionId);
  const step = (by: number) => {
    const to = tabs[at + by];
    if (to) onOpen(to.id);
  };
  useSwipe(ref, { enabled: swipe && at >= 0, onPrev: () => step(-1), onNext: () => step(1) });
  const hasTab = at >= 0;
  return (
    <div
      ref={ref}
      className="agents-detail"
      role={hasTab ? "tabpanel" : undefined}
      id={hasTab ? `panel-agent-${sessionId}` : undefined}
      aria-labelledby={hasTab ? `tab-agent-${sessionId}` : undefined}
    >
      <Outlet />
    </div>
  );
}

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

  const start = () => setStartOpen(true);
  return (
    <>
      <ListDetail
        hasSelection={selected}
        backTo={fromDashboard ? "/" : "/agents"}
        backLabel={fromDashboard ? "Back to the dashboard" : "Back to the list"}
        listLabel="Agents list"
        placeholder={
          <>
            <Landing />
            <ConnectionBanner />
            <p className="type-body-medium">Pick an agent to follow it.</p>
          </>
        }
        detail={
          <>
            <ConnectionBanner />
            <ActiveTabs sessions={tabs} selectedId={sessionId ?? null} onSelect={openSession} />
            <DetailPanel tabs={tabs} sessionId={sessionId ?? null} swipe={!atLeast(bp, "expanded")} onOpen={openSession} />
          </>
        }
        list={
          <>
            {!selected && compact && <ConnectionBanner />}
            <AgentsList selectedId={sessionId ?? null} onStart={start} />
          </>
        }
      />
      {compact && !selected && <Fab icon="add" label="Start an agent" className="agents-fab" disabled={!online} onClick={start} />}
      <StartAgentDialog open={startOpen} onClose={() => setStartOpen(false)} />
    </>
  );
}
