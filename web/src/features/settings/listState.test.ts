import { describe, expect, it } from "vitest";
import { listState } from "./listState";

describe("the state of a list", () => {
  it("is empty only after a successful answer with no items", () => {
    expect(listState({ isSuccess: true, isError: false, data: [], fetchStatus: "idle" })).toBe("empty");
    expect(listState({ isSuccess: false, isError: false, data: undefined, fetchStatus: "fetching" })).toBe("loading");
    expect(listState({ isSuccess: false, isError: false, data: undefined, fetchStatus: "paused" })).toBe("loading");
  });

  it("is a failure when the request was dropped or failed, never empty", () => {
    expect(listState({ isSuccess: false, isError: false, data: undefined, fetchStatus: "idle" })).toBe("error");
    expect(listState({ isSuccess: false, isError: true, data: undefined, fetchStatus: "idle" })).toBe("error");
  });
});
