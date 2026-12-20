import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect } from "react";
import { useActiveTabs } from "./lib/useAgentRoots";

/** Shown where no agent is open beside the lane: the first active agent opens in its place, so the tab strip shows. It acts only while the address is still /agents, never while a navigation away is under way. */
export function Landing() {
  const navigate = useNavigate();
  const atIndex = useLocation({ select: (l) => l.pathname.replace(/\/$/, "") === "/agents" });
  const first = useActiveTabs(null)[0]?.id;
  useEffect(() => {
    if (atIndex && first) void navigate({ to: "/agents/$sessionId", params: { sessionId: first }, search: (prev) => (prev.agent ? { agent: prev.agent } : {}), replace: true });
  }, [atIndex, first, navigate]);
  return null;
}
