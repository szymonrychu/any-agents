import { useNavigate } from "@tanstack/react-router";
import { useEffect } from "react";
import { useActiveTabs } from "./lib/useAgentRoots";

/** Shown where no agent is open beside the lane: the first active agent opens in its place, so the tab strip shows. */
export function Landing() {
  const navigate = useNavigate();
  const first = useActiveTabs(null)[0]?.id;
  useEffect(() => {
    if (first) void navigate({ to: "/agents/$sessionId", params: { sessionId: first }, search: (prev) => (prev.agent ? { agent: prev.agent } : {}), replace: true });
  }, [first, navigate]);
  return null;
}
