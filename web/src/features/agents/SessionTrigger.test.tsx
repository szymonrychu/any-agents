// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from "@tanstack/react-router";
import { describe, expect, it, vi } from "vitest";
import type { Session } from "@/api";
import { SessionTrigger } from "./SessionTrigger";

const parent = { id: "p1", title: "Parent" };

vi.mock("@/api", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  useSessions: () => ({ data: [parent] }),
}));

const base: Session = {
  id: "c1",
  parentId: null,
  title: "Child",
  agent: "chat",
  state: "idle",
  startedBy: { kind: "person", name: "alex", at: "2026-12-20T10:00:00Z" },
  createdAt: "2026-12-20T10:00:00Z",
  updatedAt: "2026-12-20T10:00:00Z",
  liveLine: null,
  queuePosition: null,
  waitingFor: null,
  childCount: 0,
  archived: false,
  failure: null,
  project: null,
  runId: null,
  subagents: [],
};

function mount(session: Session) {
  const root = createRootRoute({ component: Outlet });
  const index = createRoute({ getParentRoute: () => root, path: "/", component: () => <SessionTrigger session={session} /> });
  const others = ["agents/$sessionId", "webhooks/$name", "schedules/$name", "specifications/$spec", "messages/$channel"].map((path) =>
    createRoute({ getParentRoute: () => root, path, component: () => null }),
  );
  const router = createRouter({ routeTree: root.addChildren([index, ...others]), history: createMemoryHistory({ initialEntries: ["/"] }) });
  render(<RouterProvider router={router} />);
}

const hrefs = async () => (await screen.findAllByRole("link")).map((l) => [l.textContent, l.getAttribute("href")]);

describe("session trigger", () => {
  it("links what started the agent and its rooms", async () => {
    mount({ ...base, parentId: "p1", rooms: [{ name: "spawn-s-history-1", role: "child", state: "open" }] });
    expect(await hrefs()).toEqual([["Parent", "/agents/p1"], ["spawn-s-history-1", "/messages/spawn-s-history-1"]]);
  });

  it("links a webhook, a schedule and a spec", async () => {
    mount({ ...base, trigger: { source: "webhook", ref: "github/review" } });
    expect(await hrefs()).toEqual([["github", "/webhooks/github"]]);
  });

  it("links a schedule", async () => {
    mount({ ...base, trigger: { source: "schedule", ref: "weekly-rotation" } });
    expect(await hrefs()).toEqual([["weekly-rotation", "/schedules/weekly-rotation"]]);
  });

  it("links a spec wake", async () => {
    mount({ ...base, trigger: { source: "webhook", ref: "sdd:queue-limits" } });
    expect(await hrefs()).toEqual([["queue-limits", "/specifications/queue-limits"]]);
  });

  it("says who started it without a link for a person", async () => {
    mount(base);
    expect(await screen.findByText("Started by you")).toBeTruthy();
    expect(screen.queryAllByRole("link")).toEqual([]);
  });
});
