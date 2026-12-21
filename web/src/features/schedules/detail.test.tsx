// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { RouterProvider, createMemoryHistory, createRoute, createRootRoute, createRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import ScheduleDetail from "./detail";

vi.mock("@/ui/Icon", () => ({ Icon: () => null }));
const shown = vi.hoisted(() => [] as string[]);

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Button: ({ children, onClick, disabled }: { children: ReactNode; onClick?: () => void; disabled?: boolean }) => (
    <button onClick={onClick} disabled={disabled}>
      {children}
    </button>
  ),
  Switch: () => null,
  IconButton: () => null,
  Menu: () => null,
  Dialog: () => null,
  useSnackbar: () => ({ show: (m: { message: string }) => shown.push(m.message), dismiss: () => {} }),
}));

vi.mock("../triggers/SpecEditor", () => ({ SpecEditor: () => null }));

vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
vi.stubGlobal("matchMedia", (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }));

afterEach(() => localStorage.clear());

describe("schedule detail", () => {
  it("names the project the schedule is bound to, and Run now says where the run started", async () => {
    const root = createRootRoute();
    const route = createRoute({ getParentRoute: () => root, path: "/schedules/$name", component: ScheduleDetail });
    const router = createRouter({ routeTree: root.addChildren([route]), history: createMemoryHistory({ initialEntries: ["/schedules/weekly-drift"] }) });
    render(
      <ConsoleProvider backend={new MockBackend({ scenario: "calm", frozen: true, latency: 0 })}>
        <RouterProvider router={router} />
      </ConsoleProvider>,
    );
    await screen.findByText("Default");
    fireEvent.click(await screen.findByRole("button", { name: /Run now/ }));
    await waitFor(() => expect(shown).toContain("Run started in Default"));
  });
});
