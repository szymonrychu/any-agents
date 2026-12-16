import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useEditable } from "./useEditable";

interface F {
  name: string;
  limit: number;
}

const v1: F = { name: "a", limit: 1 };

function setup(initial: [F, number] = [v1, 1]) {
  return renderHook(({ s, v }: { s: F; v: number }) => useEditable(s, v), { initialProps: { s: initial[0], v: initial[1] } });
}

describe("useEditable", () => {
  it("shows the server and follows it while nothing is edited", () => {
    const h = setup();
    expect(h.result.current.dirty).toBe(false);
    h.rerender({ s: { name: "b", limit: 1 }, v: 2 });
    expect(h.result.current.value.name).toBe("b");
    expect(h.result.current.baseVersion).toBe(2);
    expect(h.result.current.stale).toBe(false);
  });

  it("counts each field that differs, and not one that was set back", () => {
    const h = setup();
    act(() => h.result.current.set({ name: "x" }));
    act(() => h.result.current.set({ limit: 5 }));
    expect(h.result.current.changed).toEqual(["name", "limit"]);
    act(() => h.result.current.set({ limit: 1 }));
    expect(h.result.current.changed).toEqual(["name"]);
    act(() => h.result.current.set({ name: "a" }));
    expect(h.result.current.dirty).toBe(false);
  });

  it("is stale when the server moves on under edits, and keeps the base", () => {
    const h = setup();
    act(() => h.result.current.set({ name: "mine" }));
    h.rerender({ s: { name: "theirs", limit: 9 }, v: 2 });
    const r = h.result.current;
    expect(r.stale).toBe(true);
    expect(r.baseVersion).toBe(1);
    expect(r.value).toEqual({ name: "mine", limit: 1 });
    expect(r.theirs).toEqual({ name: "theirs", limit: 9 });
  });

  it("use theirs drops the edits and takes the new version", () => {
    const h = setup();
    act(() => h.result.current.set({ name: "mine" }));
    h.rerender({ s: { name: "theirs", limit: 9 }, v: 2 });
    act(() => h.result.current.takeTheirs());
    expect(h.result.current.value).toEqual({ name: "theirs", limit: 9 });
    expect(h.result.current.dirty).toBe(false);
    expect(h.result.current.baseVersion).toBe(2);
  });

  it("keep mine re-bases the edits on the new version", () => {
    const h = setup();
    act(() => h.result.current.set({ name: "mine" }));
    h.rerender({ s: { name: "theirs", limit: 9 }, v: 2 });
    act(() => h.result.current.keepMine());
    const r = h.result.current;
    expect(r.stale).toBe(false);
    expect(r.baseVersion).toBe(2);
    expect(r.value).toEqual({ name: "mine", limit: 9 });
    expect(r.changed).toEqual(["name"]);
  });

  it("discard goes back to the server", () => {
    const h = setup();
    act(() => h.result.current.set({ name: "mine" }));
    act(() => h.result.current.discard());
    expect(h.result.current.value).toEqual(v1);
  });
});
