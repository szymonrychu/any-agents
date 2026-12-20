import { describe, expect, it } from "vitest";
import { actionsFor } from "./model";

describe("actionsFor", () => {
  it("offers cancel for waiting and running runs", () => {
    expect(actionsFor({ state: "queued" })).toEqual(["cancel"]);
    expect(actionsFor({ state: "running" })).toEqual(["cancel"]);
  });

  it("offers cancel for every active state", () => {
    for (const state of ["running", "starting", "waiting_input", "waiting_approval", "recovering"]) expect(actionsFor({ state })).toEqual(["cancel"]);
    expect(actionsFor({ state: "recovering", waitReason: { code: "stop_not_confirmed" } })).toEqual(["release"]);
  });

  it("offers retry for failed and cancelled runs", () => {
    expect(actionsFor({ state: "failed" })).toEqual(["retry"]);
    expect(actionsFor({ state: "cancelled" })).toEqual(["retry"]);
  });

  it("offers release only for a run whose stop was not confirmed", () => {
    expect(actionsFor({ state: "queued", waitReason: { code: "stop_not_confirmed" } })).toEqual(["release"]);
    expect(actionsFor({ state: "queued", waitReason: { code: "quota" } })).toEqual(["cancel"]);
  });
});
