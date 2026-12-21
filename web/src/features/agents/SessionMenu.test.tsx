// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from "@tanstack/react-router";
import type { ReactElement, ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import type { Session } from "@/api";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { SessionMenu } from "./SessionMenu";

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  IconButton: ({ label }: { label: string }) => <button type="button">{label}</button>,
  Menu: ({ trigger, children }: { trigger: ReactElement; children: ReactNode }) => (
    <>
      {trigger}
      <div role="menu">{children}</div>
    </>
  ),
  MenuItem: ({ children, onSelect }: { children: ReactNode; onSelect?: () => void }) => (
    <button type="button" role="menuitem" onClick={() => onSelect?.()}>
      {children}
    </button>
  ),
  Dialog: ({ open, title }: { open: boolean; title: string }) => (open ? <div role="dialog">{title}</div> : null),
  TextField: () => null,
  useSnackbar: () => ({ show: () => {} }),
}));

const base: Session = {
  id: "s-4k",
  parentId: null,
  title: "Agent",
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
  const index = createRoute({ getParentRoute: () => root, path: "/", component: () => <SessionMenu session={session} /> });
  const router = createRouter({ routeTree: root.addChildren([index]), history: createMemoryHistory({ initialEntries: ["/"] }) });
  render(
    <ConsoleProvider backend={new MockBackend({ scenario: "calm", frozen: true, latency: 0 })}>
      <RouterProvider router={router} />
    </ConsoleProvider>,
  );
}

describe("session menu", () => {
  it("the More menu offers Rename, Archive and Delete, and Review changes only with a change set", async () => {
    mount(base);
    await waitFor(() => expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["Rename", "Archive", "Delete", "Copy session id"]));
    fireEvent.click(screen.getByRole("menuitem", { name: "Archive" }));
    expect(screen.getByRole("dialog").textContent).toBe("Archive this agent?");
  });

  it("offers Review changes for a session with a change set", async () => {
    mount({ ...base, id: "s-registry" });
    expect(await screen.findByRole("menuitem", { name: "Review changes" })).toBeTruthy();
  });
});
