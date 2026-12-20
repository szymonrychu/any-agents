// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { AddToTemplate } from "./AddToTemplate";

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Dialog: ({ open, children, actions }: { open: boolean; children: ReactNode; actions?: ReactNode }) =>
    open ? (
      <div>
        {children}
        {actions}
      </div>
    ) : null,
  Button: ({ children, onClick, disabled }: { children: string; onClick: () => void; disabled?: boolean }) => (
    <button type="button" onClick={onClick} disabled={disabled}>
      {children}
    </button>
  ),
  Checkbox: ({ label, checked, onChange, disabled }: { label: string; checked: boolean; onChange: (c: boolean) => void; disabled?: boolean }) => (
    <input type="checkbox" aria-label={label} checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
  ),
}));

const skillNames = async (backend: MockBackend, kind: string, name: string, inline: boolean) => {
  const o = await backend.api.getConfigObject(kind, "kagent", name);
  const spec = o.object.spec as { skills?: { name: string }[]; template?: { inline?: { skills?: { name: string }[] } } };
  return ((inline ? spec.template?.inline?.skills : spec.skills) ?? []).map((s) => s.name);
};

describe("add skills to templates", () => {
  it("one confirm writes the closure to every picked template and inline agent, with a result per target", async () => {
    const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
    render(
      <ConsoleProvider backend={backend}>
        <AddToTemplate names={["review-diff", "bump-chart"]} open onClose={() => {}} />
      </ConsoleProvider>,
    );
    expect(await screen.findByText("Adds 3 skills: review-diff, bump-chart; also adds check-spec (needed by review-diff)")).toBeTruthy();
    fireEvent.click(await screen.findByRole("checkbox", { name: "coder" }));
    fireEvent.click(await screen.findByRole("checkbox", { name: "local-chat (inline template)" }));
    expect(await screen.findByText("coder: review-diff: any-agents/session_get is not bound by this template")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(await screen.findByText("coder: added check-spec, review-diff, bump-chart; review-diff: any-agents/session_get not bound")).toBeTruthy();
    expect(screen.getByText("local-chat: added check-spec, review-diff, bump-chart; review-diff: any-agents/session_get not bound")).toBeTruthy();
    await waitFor(async () => {
      expect(await skillNames(backend, "agenttemplates", "coder", false)).toEqual(["check-spec", "review-diff", "bump-chart"]);
      expect(await skillNames(backend, "agents", "local-chat", true)).toEqual(["check-spec", "review-diff", "bump-chart"]);
    });
  });

  it("a skill whose bundle is not exported yet disables Add", async () => {
    const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
    const real = backend.api.getSkillsClosure.bind(backend.api);
    backend.api.getSkillsClosure = async (n) => (await real(n)).map((m) => ({ ...m, artifact: "" }));
    render(
      <ConsoleProvider backend={backend}>
        <AddToTemplate names={["bump-chart"]} open onClose={() => {}} />
      </ConsoleProvider>,
    );
    expect(await screen.findByText("bundle not exported yet: bump-chart")).toBeTruthy();
    fireEvent.click(await screen.findByRole("checkbox", { name: "coder" }));
    expect((screen.getByRole("button", { name: "Add" }) as HTMLButtonElement).disabled).toBe(true);
  });
});
