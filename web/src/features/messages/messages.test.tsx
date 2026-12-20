// @vitest-environment jsdom
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import type { MockApi } from "@/api/mock/api";
import { setTenant } from "@/api/http/tenants";
import { MessagesView } from "./index";

vi.mock("@/ui/Icon", () => ({ Icon: () => null }));

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Button: ({ children, onClick, disabled }: { children: ReactNode; onClick?: () => void; disabled?: boolean }) => (
    <button type="button" onClick={onClick} disabled={disabled}>
      {children}
    </button>
  ),
  Switch: ({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) => (
    <input type="checkbox" aria-label={label} checked={checked} onChange={(e) => onChange(e.target.checked)} />
  ),
  Dialog: ({ open, children, actions }: { open: boolean; children: ReactNode; actions?: ReactNode }) =>
    open ? (
      <div>
        {children}
        {actions}
      </div>
    ) : null,
  TextField: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => (
    <input aria-label={label} value={value} onChange={onChange} />
  ),
  TextArea: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => (
    <textarea aria-label={label} value={value} onChange={onChange} />
  ),
  Badge: ({ children }: { children: ReactNode }) => <span>{children}</span>,
  Skeleton: () => <span />,
  Select: () => null,
}));

const ADMIN = ["Archive", "Invite", "Remove"];

vi.stubGlobal("matchMedia", (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }));

function mount(backend: MockBackend) {
  const root = createRootRoute({ component: Outlet });
  const messages = createRoute({ getParentRoute: () => root, path: "messages", component: MessagesView });
  const index = createRoute({ getParentRoute: () => messages, path: "/", component: () => null });
  const channel = createRoute({ getParentRoute: () => messages, path: "$channel", component: () => null });
  const router = createRouter({ routeTree: root.addChildren([messages.addChildren([index, channel])]), history: createMemoryHistory({ initialEntries: ["/messages"] }) });
  render(
    <ConsoleProvider backend={backend}>
      <RouterProvider router={router} />
    </ConsoleProvider>,
  );
  return router;
}

function setup() {
  const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
  return { backend, router: mount(backend) };
}

async function open(name: string) {
  fireEvent.click(await screen.findByRole("link", { name: new RegExp(`^${name}`) }));
  await screen.findByRole("heading", { name });
}

afterEach(() => setTenant("messages", ""));

describe("messages page", () => {
  it("the channel lane lists channels, then direct messages, and the clicked tile is the current one", async () => {
    setTenant("messages", "default");
    const { router } = setup();
    const lane = await screen.findByRole("navigation", { name: "Channels" });
    await within(lane).findByRole("link", { name: /^dm-owner-implementor/ });
    const names = within(lane).getAllByRole("link").map((l) => l.textContent ?? "");
    expect(names.map((n) => n.replace(/\d+$/, ""))).toEqual(["build", "research", "dm-owner-implementor"]);
    expect(within(lane).getByRole("link", { name: /^build, \d+ unread/ })).toBeTruthy();
    const build = within(lane).getByRole("link", { name: /^build/ });
    fireEvent.click(build);
    await waitFor(() => expect(router.state.location.pathname).toBe("/messages/build"));
    expect(within(lane).getByRole("link", { name: /^build/ }).getAttribute("aria-current")).toBe("page");
  });

  it("the owner sees create, archive, unarchive, invite and remove", async () => {
    setTenant("messages", "default");
    setup();
    await open("build");
    await screen.findAllByText("Remove");
    for (const action of ADMIN) expect(screen.getAllByText(action).length).toBeGreaterThan(0);
    expect(screen.getByLabelText("New channel")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show archived" }));
    await open("release-0-9");
    await screen.findByText("Unarchive");
  });

  it("a member does not", async () => {
    setTenant("messages", "team");
    setup();
    await open("build");
    await screen.findByText("implementor");
    fireEvent.click(screen.getByRole("button", { name: "Show archived" }));
    await open("release-0-9");
    for (const action of [...ADMIN, "Unarchive"]) expect(screen.queryByText(action)).toBeNull();
    expect(screen.queryByLabelText("New channel")).toBeNull();
  });

  it("a streamed message appears in the open channel without a refetch", async () => {
    setTenant("messages", "default");
    const { backend } = setup();
    const mock = backend.api as MockApi;
    await open("build");
    await screen.findByText(/The build is green/);
    const list = vi.spyOn(mock, "listMessages");
    act(() => mock.messages.arrive("build", "kagent/reviewer", "Review done, two comments."));
    await waitFor(() => expect(screen.getByText("Review done, two comments.")).toBeTruthy());
    expect(list).not.toHaveBeenCalled();
  });

  it("a tenant switch reconnects the stream", async () => {
    setTenant("messages", "default");
    const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
    const mock = backend.api as MockApi;
    const closes: ReturnType<typeof vi.fn>[] = [];
    const stream = vi.spyOn(mock, "streamMessages").mockImplementation(() => {
      const close = vi.fn();
      closes.push(close);
      return close;
    });
    mount(backend);
    await open("build");
    await waitFor(() => expect(stream).toHaveBeenCalledTimes(1));
    act(() => setTenant("messages", "team"));
    await waitFor(() => expect(stream).toHaveBeenCalledTimes(2));
    expect(closes[0]).toHaveBeenCalled();
  });
});
