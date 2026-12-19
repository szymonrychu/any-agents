// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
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
  Select: ({ label, value, onChange, options }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string; disabled?: boolean }[] }) => (
    <select aria-label={label} value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="" />
      {options.map((o) => (
        <option key={o.value} value={o.value} disabled={o.disabled}>
          {o.label}
        </option>
      ))}
    </select>
  ),
  Button: ({ children, onClick, disabled }: { children: string; onClick: () => void; disabled?: boolean }) => (
    <button type="button" onClick={onClick} disabled={disabled}>
      {children}
    </button>
  ),
}));

vi.mock("./fields", () => ({ ListWidget: () => null }));

const setIn = (js: unknown, path: Path, value: unknown): unknown => {
  const out = structuredClone(js) as Record<string, unknown>;
  let cur = out;
  for (const seg of path.slice(0, -1)) cur = cur[seg as string] as Record<string, unknown>;
  cur[path[path.length - 1] as string] = value;
  return out;
};

const PATH: Path = ["spec", "skills"];
const desc = { path: PATH, key: "skills", title: "Skills", kind: "list", required: false, hints: [] } as never;
const SHA = "7d2e4f6a8b0c1d3e5f7a9b1c3d5e7f90a2b4c6d8";
const entry = (name: string) => ({ name, source: { git: { url: "https://github.com/example-org/agent-skills", commit: SHA }, path: `skills/${name}` } });

async function setup() {
  let latest: unknown;
  const Harness = () => {
    const [js, setJs] = useState<unknown>({ kind: "AgentTemplate", spec: { skills: [] } });
    latest = js;
    const ops = {
      append: (p: Path, v: unknown) => setJs((j: unknown) => setIn(j, p, [...(getAt(j, p) as unknown[]), v])),
    } as unknown as FormOps;
    return (
      <FormCtx value={{ kind: "AgentTemplate", js, ops, problems: new Map(), readOnly: false, refNames: () => [], secretShapes: () => [], showInYaml: () => {} }}>
        <SkillsWidget desc={desc} path={PATH} />
      </FormCtx>
    );
  };
  const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
  render(
    <ConsoleProvider backend={backend}>
      <Harness />
    </ConsoleProvider>,
  );
  await screen.findByRole("option", { name: /review-diff/ });
  return () => getAt(latest, PATH);
}

describe("skills widget", () => {
  it("picking an imported skill writes its pinned git source", async () => {
    const value = await setup();
    fireEvent.change(screen.getByLabelText("Add a skill"), { target: { value: "bump-chart" } });
    expect(value()).toEqual([entry("bump-chart")]);
  });

  it("shows a native skill disabled with the reason", async () => {
    await setup();
    const option = screen.getByRole("option", { name: /triage-alert/ }) as HTMLOptionElement;
    expect(option.disabled).toBe(true);
    expect(option.textContent).toContain("cannot be mounted");
  });

  it("Add category adds every mountable skill of the category once", async () => {
    const value = await setup();
    fireEvent.change(screen.getByLabelText("Category"), { target: { value: "review" } });
    fireEvent.click(screen.getByRole("button", { name: "Add category" }));
    fireEvent.click(screen.getByRole("button", { name: "Add category" }));
    expect(value()).toEqual([entry("review-diff"), entry("check-spec")]);
  });
});
