// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import type { Path } from "../model/path";
import { FormCtx, getAt } from "./context";
import type { FormOps } from "./context";
import { SecretRefWidget } from "./fields";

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
  TextField: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <input aria-label={label} value={value} onChange={onChange as never} />,
  IconButton: ({ label }: { label: string }) => <button type="button" aria-label={label} />,
}));

const setIn = (js: unknown, path: Path, value: unknown): unknown => {
  const out = structuredClone(js) as Record<string, unknown>;
  let cur = out;
  for (const seg of path.slice(0, -1)) cur = cur[seg as string] as Record<string, unknown>;
  cur[path[path.length - 1] as string] = value;
  return out;
};

const PATH: Path = ["spec", "apiKeySecretRef"];
const leaf = (key: string) => ({ path: [...PATH, key], key, title: key, kind: "string", required: true, hints: [] });
const desc = { path: PATH, key: "apiKeySecretRef", title: "API key", kind: "secretRef", required: false, hints: [], children: [leaf("name"), leaf("key")] } as never;

const SHAPES = [
  { name: "anthropic-key", namespace: "agents", keys: ["api-key"] },
  { name: "forge", namespace: "agents", keys: ["token", "ssh-key"] },
];

describe("secret picker", () => {
  it("picking an exposed Secret offers only its keys and writes name and key", () => {
    let latest: unknown;
    const Harness = () => {
      const [js, setJs] = useState<unknown>({ spec: { apiKeySecretRef: {} } });
      latest = js;
      const ops = { set: (p: Path, v: unknown) => setJs((j: unknown) => setIn(j, p, v)), remove: () => {} } as unknown as FormOps;
      return (
        <FormCtx value={{ js, ops, problems: new Map(), readOnly: false, refNames: () => [], namespace: "agents", secretShapes: () => SHAPES, showInYaml: () => {} }}>
          <SecretRefWidget desc={desc} path={PATH} />
        </FormCtx>
      );
    };
    render(<Harness />);
    fireEvent.change(screen.getByLabelText("Secret name"), { target: { value: "forge" } });
    const offered = Array.from(screen.getByLabelText("Key in the secret").querySelectorAll("option")).map((o) => o.textContent);
    expect(offered).toEqual(["", "token", "ssh-key"]);
    fireEvent.change(screen.getByLabelText("Key in the secret"), { target: { value: "ssh-key" } });
    expect(getAt(latest, PATH)).toEqual({ name: "forge", key: "ssh-key" });
  });
});
