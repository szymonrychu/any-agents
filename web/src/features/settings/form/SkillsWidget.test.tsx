// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import type { Path } from "../model/path";
import { FormCtx, getAt } from "./context";
import type { FormOps } from "./context";
import { SkillsWidget } from "./SkillsWidget";

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Button: ({ children, onClick, disabled }: { children: string; onClick: () => void; disabled?: boolean }) => (
    <button type="button" onClick={onClick} disabled={disabled}>
      {children}
    </button>
  ),
  IconButton: ({ label, onClick, disabled }: { label: string; onClick?: () => void; disabled?: boolean }) => <button type="button" aria-label={label} onClick={onClick} disabled={disabled} />,
  Checkbox: ({ label, checked, onChange, disabled }: { label: string; checked: boolean; onChange: (c: boolean) => void; disabled?: boolean }) => (
    <input type="checkbox" aria-label={label} checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
  ),
  SearchField: ({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) => <input aria-label={label} value={value} onChange={(e) => onChange(e.target.value)} />,
}));

const setIn = (js: unknown, path: Path, value: unknown): unknown => {
  const out = structuredClone(js) as Record<string, unknown>;
  let cur = out;
  for (const seg of path.slice(0, -1)) cur = cur[seg as string] as Record<string, unknown>;
  cur[path[path.length - 1] as string] = value;
  return out;
};

const PATH: Path = ["spec", "skills"];
const desc = { path: PATH, key: "skills", title: "Skills", kind: "list", required: false, hints: [] } as never;
const entry = (name: string) => ({ name, source: { oci: `harbor.example.com/skills/default/categories/eng@sha256:${"a".repeat(64)}`, path: name } });

async function setup(backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 })) {
  let latest: unknown;
  const Harness = () => {
    const [js, setJs] = useState<unknown>({ kind: "AgentTemplate", spec: { skills: [], tools: [] } });
    latest = js;
    const ops = {
      append: (p: Path, v: unknown) => setJs((j: unknown) => setIn(j, p, [...(getAt(j, p) as unknown[]), v])),
      remove: (p: Path) => setJs((j: unknown) => setIn(j, p.slice(0, -1), (getAt(j, p.slice(0, -1)) as unknown[]).filter((_, i) => i !== p[p.length - 1]))),
    } as unknown as FormOps;
    return (
      <FormCtx value={{ kind: "AgentTemplate", js, ops, problems: new Map(), readOnly: false, refNames: () => [], secretShapes: () => [], showInYaml: () => {} }}>
        <SkillsWidget desc={desc} path={PATH} />
      </FormCtx>
    );
  };
  render(
    <ConsoleProvider backend={backend}>
      <Harness />
    </ConsoleProvider>,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Add skills" }));
  await screen.findByRole("checkbox", { name: "review-diff" });
  return () => getAt(latest, PATH);
}

describe("skills widget", () => {
  it("has no inline editor: no Add skill button and no name or source textbox", async () => {
    await setup();
    expect(screen.queryByRole("button", { name: /^Add skill$/ })).toBeNull();
    expect(screen.queryByRole("textbox", { name: /name|source/i })).toBeNull();
  });

  it("one multi-pick adds the skills with their dependencies, and a needed skill cannot be deleted", async () => {
    const value = await setup();
    fireEvent.click(screen.getByRole("checkbox", { name: "review-diff" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "bump-chart" }));
    expect(await screen.findByText("also adds check-spec (needed by review-diff)")).toBeTruthy();
    expect(screen.getByText("review-diff: any-agents/session_get is not bound by this template")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Add selected" }));
    await waitFor(() => expect(value()).toEqual([entry("check-spec"), entry("review-diff"), entry("bump-chart")]));
    expect(screen.getByText("needed by review-diff")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Remove skill check-spec" }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Remove skill bump-chart" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("a member without an exported bundle blocks Add selected and writes nothing", async () => {
    const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
    const real = backend.api.getSkillsClosure.bind(backend.api);
    backend.api.getSkillsClosure = async (names: string[]) => (await real(names)).map((m) => (m.name === "bump-chart" ? { ...m, artifact: "", artifactPath: "" } : m));
    await setup(backend);
    fireEvent.click(screen.getByRole("checkbox", { name: "bump-chart" }));
    expect(await screen.findByText("bump-chart: bundle not exported yet, try again shortly")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Add selected" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("a category header selects the whole category and shows an unpublished skill disabled", async () => {
    await setup();
    fireEvent.click(screen.getByRole("checkbox", { name: "review" }));
    expect((screen.getByRole("checkbox", { name: "review-diff" }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole("checkbox", { name: "check-spec" }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole("checkbox", { name: "triage-alert" }) as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText("not published yet", { selector: "[data-skill='triage-alert'] *" })).toBeTruthy();
  });
});
