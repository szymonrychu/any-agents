// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { RouterProvider, createMemoryHistory, createRootRoute, createRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { setProject } from "@/api/http/tenants";
import Dashboard from "@/features/dashboard";

vi.mock("@/ui/Icon", () => ({ Icon: () => null }));

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  List: ({ children }: { children: ReactNode }) => <ul>{children}</ul>,
  ListItem: ({ overline, supporting, children }: { overline?: ReactNode; supporting?: ReactNode; children: ReactNode }) => (
    <li>
      <span>{overline}</span>
      <span>{children}</span>
      <span>{supporting}</span>
    </li>
  ),
}));

vi.stubGlobal("matchMedia", (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }));

afterEach(() => localStorage.clear());

describe("global view", () => {
  it("shows the global agents with their binding and state, never another project's titles, and keeps the system health", async () => {
    setProject("global");
    const root = createRootRoute({ component: Dashboard });
    const router = createRouter({ routeTree: root, history: createMemoryHistory({ initialEntries: ["/"] }) });
    render(
      <ConsoleProvider backend={new MockBackend({ scenario: "calm", frozen: true, latency: 0 })}>
        <RouterProvider router={router} />
      </ConsoleProvider>,
    );
    await screen.findByText("Bound to trading");
    expect(screen.queryByText("Weekly cost report")).toBeNull();
    expect(screen.queryByText("Library cleanup: duplicate 4K originals")).toBeNull();
    await screen.findByText(/The sender is not on the list of senders/);
    expect(screen.queryByText(/Started or joined a run/)).toBeNull();
    await screen.findByText(/^System: all \d+ parts work/);
  });
});
