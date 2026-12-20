// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { StreamController } from "@/api/stream";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { setProject } from "@/api/http/tenants";
import { ProjectSwitcher } from "./ProjectSwitcher";

vi.mock("@/ui/Icon", () => ({ Icon: () => null }));

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Menu: ({ trigger, children }: { trigger: ReactNode; children: ReactNode }) => (
    <>
      {trigger}
      <div role="menu">{children}</div>
    </>
  ),
  MenuItem: ({ onSelect, children }: { onSelect?: () => void; children: ReactNode }) => (
    <button type="button" role="menuitem" onClick={onSelect}>
      {children}
    </button>
  ),
}));

vi.stubGlobal("matchMedia", (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }));

const SERVICES = ["rag", "skills", "sdd", "messages"];
const read = (key: string) => localStorage.getItem(key);

function mount() {
  const root = createRootRoute({ component: () => (<><ProjectSwitcher /><Outlet /></>) });
  const index = createRoute({ getParentRoute: () => root, path: "/", component: () => null });
  const router = createRouter({ routeTree: root.addChildren([index]), history: createMemoryHistory({ initialEntries: ["/"] }) });
  render(
    <ConsoleProvider backend={new MockBackend({ scenario: "calm", frozen: true, latency: 0 })}>
      <RouterProvider router={router} />
    </ConsoleProvider>,
  );
}

afterEach(() => {
  setProject("");
  localStorage.clear();
});

describe("project switcher", () => {
  it("an unknown stored project falls back like a manual switch: queries reset and the stream restarts", async () => {
    const restart = vi.spyOn(StreamController.prototype, "restart");
    setProject("gone");
    mount();
    await waitFor(() => expect(read("any-agents.project")).toBe("default"));
    expect(restart).toHaveBeenCalled();
    restart.mockRestore();
  });

  it("choosing a project writes the project key and the four tenant keys", async () => {
    mount();
    await screen.findByRole("button", { name: /^Project, Default/ });
    await waitFor(() => expect(read("any-agents.project")).toBe("default"));
    fireEvent.click(await screen.findByText("Trading"));
    await waitFor(() => expect(read("any-agents.project")).toBe("trading"));
    for (const s of SERVICES) expect(read(`any-agents.tenant.${s}`)).toBe("trading");
  });

  it("Global keeps the project key and clears the tenant keys", async () => {
    mount();
    await screen.findByRole("button", { name: /^Project, Default/ });
    fireEvent.click(await screen.findByText("Global"));
    await waitFor(() => expect(read("any-agents.project")).toBe("global"));
    for (const s of SERVICES) expect(read(`any-agents.tenant.${s}`)).toBeNull();
  });
});
