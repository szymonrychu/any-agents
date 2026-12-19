// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import type { Path } from "../model/path";
import { FormCtx, getAt } from "./context";
import type { FormOps } from "./context";
import { PluginsWidget } from "./PluginsWidget";

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Select: ({ label, value, onChange, options }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[] }) => (
    <select aria-label={label} value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="" />
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  ),
  IconButton: ({ label }: { label: string }) => <button type="button" aria-label={label} />,
  Checkbox: ({ label, checked, onChange }: { label: string; checked: boolean; onChange: (c: boolean) => void }) => (
    <input type="checkbox" aria-label={label} checked={checked} onChange={(e) => onChange(e.target.checked)} />
  ),
}));

const setIn = (js: unknown, path: Path, value: unknown): unknown => {
  const out = structuredClone(js) as Record<string, unknown>;
  let cur = out;
  for (const seg of path.slice(0, -1)) cur = cur[seg as string] as Record<string, unknown>;
  cur[path[path.length - 1] as string] = value;
  return out;
};

const PATH: Path = ["spec", "plugins"];
const desc = { path: PATH, key: "plugins", title: "Plugins", kind: "list", required: false, hints: [] } as never;

describe("plugin bundle widget", () => {
  it("picking a catalogued plugin and two of its skills writes the pinned git source", async () => {
    let latest: unknown;
    const Harness = () => {
      const [js, setJs] = useState<unknown>({ kind: "AgentTemplate", spec: { plugins: [] } });
      latest = js;
      const ops = {
        append: (p: Path, v: unknown) => setJs((j: unknown) => setIn(j, p, [...(getAt(j, p) as unknown[]), v])),
        set: (p: Path, v: unknown) => setJs((j: unknown) => setIn(j, p, v)),
        remove: () => {},
      } as unknown as FormOps;
      return (
        <FormCtx value={{ kind: "AgentTemplate", js, ops, problems: new Map(), readOnly: false, refNames: () => [], secretShapes: () => [], showInYaml: () => {} }}>
          <PluginsWidget desc={desc} path={PATH} />
        </FormCtx>
      );
    };
    const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
    render(
      <ConsoleProvider backend={backend}>
        <Harness />
      </ConsoleProvider>,
    );
    await screen.findByRole("option", { name: "chart-helpers" });
    fireEvent.change(screen.getByLabelText("Add a plugin"), { target: { value: "pl-2" } });
    fireEvent.click(await screen.findByLabelText("bump-chart"));
    fireEvent.click(screen.getByLabelText("lint-values"));
    expect(getAt(latest, PATH)).toEqual([
      {
        source: { git: { url: "https://github.com/example-org/chart-plugins", commit: "9b8a7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b" }, path: "charts" },
        skills: ["bump-chart", "lint-values"],
      },
    ]);
  });
});
