// @vitest-environment jsdom
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import type { MockApi } from "@/api/mock/api";
import { setTenant } from "@/api/http/tenants";
import { MessagesView } from "./index";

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
  List: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  ListItem: ({ children, trailing, onClick }: { children: ReactNode; trailing?: ReactNode; onClick?: () => void }) => (
    <button type="button" onClick={onClick}>
      {children}
      {trailing}
    </button>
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
}));

const ADMIN = ["New channel", "Archive", "Invite", "Remove"];

function setup() {
  const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
  render(
    <ConsoleProvider backend={backend}>
      <MessagesView />
    </ConsoleProvider>,
  );
  return backend;
}

async function open(name: string) {
  fireEvent.click((await screen.findByText(name)).closest("button")!);
  await screen.findByRole("heading", { name });
}

afterEach(() => setTenant("messages", ""));

describe("messages page", () => {
  it("the owner sees create, archive, unarchive, invite and remove", async () => {
    setTenant("messages", "default");
    setup();
    await open("build");
    await screen.findAllByText("Remove");
    for (const action of ADMIN) expect(screen.getAllByText(action).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByLabelText("Show archived"));
    await open("release-0-9");
    await screen.findByText("Unarchive");
  });

  it("a member does not", async () => {
    setTenant("messages", "team");
    setup();
    await open("build");
    await screen.findByText("implementor");
    fireEvent.click(screen.getByLabelText("Show archived"));
    await open("release-0-9");
    for (const action of [...ADMIN, "Unarchive"]) expect(screen.queryByText(action)).toBeNull();
  });

  it("a streamed message appears in the open channel without a refetch", async () => {
    setTenant("messages", "default");
    const backend = setup();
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
    render(
      <ConsoleProvider backend={backend}>
        <MessagesView />
      </ConsoleProvider>,
    );
    await waitFor(() => expect(stream).toHaveBeenCalledTimes(1));
    act(() => setTenant("messages", "team"));
    await waitFor(() => expect(stream).toHaveBeenCalledTimes(2));
    expect(closes[0]).toHaveBeenCalled();
  });
});
