// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import Projects from "./projects";

vi.mock("@/ui/Icon", () => ({ Icon: () => null }));
vi.mock("@/app/Page", () => ({
  Page: ({ children, actions }: { children: ReactNode; actions?: ReactNode }) => (
    <>
      {actions}
      {children}
    </>
  ),
}));
vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Button: ({ children, onClick, disabled, ...rest }: { children: ReactNode; onClick?: () => void; disabled?: boolean } & Record<string, unknown>) => (
    <button type="button" aria-label={rest["aria-label"] as string | undefined} disabled={disabled} onClick={onClick}>
      {children}
    </button>
  ),
  useSnackbar: () => ({ show: () => {} }),
  Skeleton: () => null,
  Dialog: ({ title, children, actions }: { title: string; children: ReactNode; actions: ReactNode }) => (
    <div role="dialog" aria-label={title}>
      {children}
      {actions}
    </div>
  ),
  TextField: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <input aria-label={label} value={value} onChange={onChange} />,
  TextArea: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <textarea aria-label={label} value={value} onChange={onChange} />,
  Checkbox: ({ label, checked, disabled, onChange }: { label: string; checked: boolean; disabled?: boolean; onChange: (c: boolean) => void }) => (
    <input type="checkbox" aria-label={label} checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
  ),
}));
vi.stubGlobal("matchMedia", (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }));

function mount() {
  const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
  const root = createRootRoute({ component: () => <Outlet /> });
  const index = createRoute({ getParentRoute: () => root, path: "/", component: Projects });
  const router = createRouter({ routeTree: root.addChildren([index]), history: createMemoryHistory({ initialEntries: ["/"] }) });
  render(
    <ConsoleProvider backend={backend}>
      <RouterProvider router={router} />
    </ConsoleProvider>,
  );
  return backend;
}

const row = async (title: string) => within(await screen.findByRole("article", { name: title }));

describe("settings projects", () => {
  it("shows a declared project as read-only", async () => {
    mount();
    const r = await row("Default");
    expect(r.getByText("Declared in code")).toBeTruthy();
    expect(r.queryByRole("button", { name: /Edit|Delete/ })).toBeNull();
  });

  it("says None for a project without repositories", async () => {
    const backend = mount();
    await backend.api.createProject({ id: "bare", title: "Bare", github: [], gitlab: [], agents: [] });
    const r = await row("Bare");
    expect(r.getAllByText("None")).toHaveLength(2);
  });

  it("offers only delete on a shadowed row", async () => {
    mount();
    const r = await row("Trading");
    expect(r.getByText("Shadowed")).toBeTruthy();
    expect(r.getByRole("button", { name: "Delete Trading" })).toBeTruthy();
    expect(r.queryByRole("button", { name: "Edit Trading" })).toBeNull();
  });

  it("creates a project with the entered id, title and repositories", async () => {
    const backend = mount();
    const create = vi.spyOn(backend.api, "createProject");
    fireEvent.click(await screen.findByRole("button", { name: "New project" }));
    fireEvent.change(await screen.findByLabelText("Id"), { target: { value: "blog" } });
    fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Blog" } });
    fireEvent.change(screen.getByLabelText("GitHub repositories"), { target: { value: "blog-owner/blog\n" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ id: "blog", title: "Blog", github: ["blog-owner/blog"], gitlab: [], agents: [] }));
    expect(await screen.findByRole("article", { name: "Blog" })).toBeTruthy();
  });

  it("keeps the dialog on the created project when the agent assignment is refused", async () => {
    const backend = mount();
    vi.spyOn(backend.api, "updateProject").mockRejectedValue(new Error("an agent has runs in flight"));
    const create = vi.spyOn(backend.api, "createProject");
    fireEvent.click(await screen.findByRole("button", { name: "New project" }));
    fireEvent.change(await screen.findByLabelText("Id"), { target: { value: "blog" } });
    fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Blog" } });
    fireEvent.click(await screen.findByLabelText("researcher"));
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    expect(await screen.findByText("an agent has runs in flight")).toBeTruthy();
    expect(await screen.findByRole("article", { name: "Blog" })).toBeTruthy();
    expect(screen.queryByLabelText("Id")).toBeNull();
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
    expect(create).toHaveBeenCalledTimes(1);
  });

  it("lists pinned agents disabled with their project in the picker", async () => {
    mount();
    fireEvent.click(await screen.findByRole("button", { name: "Edit Live test" }));
    const pinned = await screen.findByLabelText("reviewer (pinned to Trading)");
    expect(pinned.hasAttribute("disabled")).toBe(true);
    expect(screen.getByLabelText("researcher").hasAttribute("disabled")).toBe(false);
  });

  it("says why a delete was refused", async () => {
    mount();
    fireEvent.click(await screen.findByRole("button", { name: "Delete Live test" }));
    fireEvent.click(within(await screen.findByRole("dialog", { name: "Delete Live test?" })).getByRole("button", { name: "Delete" }));
    expect(await screen.findByText(/agents are assigned to the project live-test/)).toBeTruthy();
  });
});
