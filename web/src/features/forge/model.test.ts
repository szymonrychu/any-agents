import { describe, expect, it } from "vitest";
import type { ForgeApproval } from "@/api";
import { forgeOffReason } from "./model";

const call = (over: Partial<ForgeApproval> = {}): ForgeApproval => ({
  id: "a", sessionId: null, state: "pending", agent: "helper", action: "merge", repository: "example-org/app", number: "12", head: null, base: "main", title: "t", text: "", link: null,
  headSha: "h1", approvable: true, checks: "passed", note: "", options: [], expiresAt: null, usedAt: null, changeId: "c1", decidedAt: null, comment: "", ...over,
});

describe("approving a call", () => {
  it("is off for a merge without changes, whatever the flag says", () => {
    expect(forgeOffReason(call({ changeId: null, approvable: true }), null)).toMatch(/cannot be approved here/);
  });

  it("is off when the server says it cannot be approved, and when the head is not the one of the call", () => {
    expect(forgeOffReason(call({ approvable: false }), "h1")).toMatch(/note above/);
    expect(forgeOffReason(call(), "h2")).toMatch(/head of the pull request changed/);
    expect(forgeOffReason(call({ headSha: null }), "h1")).toMatch(/not known/);
    expect(forgeOffReason(call(), "h1")).toBeNull();
    expect(forgeOffReason(call({ action: "open", changeId: null }), null)).toBeNull();
  });
});
