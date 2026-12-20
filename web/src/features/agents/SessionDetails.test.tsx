// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import type { Session } from "@/api";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { DetailsPanel } from "./SessionDetails";

vi.mock("@/ui/Icon", () => ({ Icon: () => null }));

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Button: ({ children }: { children: ReactNode }) => <button type="button">{children}</button>,
  IconButton: () => null,
  Dialog: () => null,
  TextField: () => null,
  useSnackbar: () => ({ show: () => {} }),
}));

vi.stubGlobal("matchMedia", (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }));

const base: Session = {
  id: "p1",
  parentId: null,
  title: "Parent",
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
  const index = createRoute({ getParentRoute: () => root, path: "/", component: () => <DetailsPanel session={session} now={Date.now()} /> });
  const channel = createRoute({ getParentRoute: () => root, path: "messages/$channel", component: () => null });
  const router = createRouter({ routeTree: root.addChildren([index, channel]), history: createMemoryHistory({ initialEntries: ["/"] }) });
  render(
    <ConsoleProvider backend={new MockBackend({ scenario: "calm", frozen: true, latency: 0 })}>
      <RouterProvider router={router} />
    </ConsoleProvider>,
  );
}

describe("session details", () => {
  it("links each room to the Messages page with its role and state", async () => {
    mount({
      ...base,
      rooms: [
        { name: "spawn-a-1", role: "parent", state: "archived" },
        { name: "spawn-b-1", role: "child", state: "open" },
      ],
    });
    const links = await screen.findAllByRole("link");
    expect(links.map((l) => l.getAttribute("href"))).toEqual(["/messages/spawn-a-1", "/messages/spawn-b-1"]);
    expect(links.map((l) => l.closest("li")?.textContent)).toEqual(["spawn-a-1, parent, archived", "spawn-b-1, child, open"]);
  });

  it("shows no Rooms row for a session without rooms", async () => {
    mount(base);
    await screen.findByText("Parent", { selector: "dd" });
    expect(screen.queryByText("Rooms")).toBeNull();
  });
});
