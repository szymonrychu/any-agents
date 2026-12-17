import { describe, expect, it } from "vitest";
import { docText, specOf } from "../triggers/specdoc";
import { setAt } from "../settings/model/doc";
import { emptyDraft, newWebhookSpec, retargetOps, validateDraft } from "./model";

const draft = () => ({ ...emptyDraft(), name: "github-reviews", secretName: "github-webhook", sources: "example-owner/app-a\nexample-owner/app-b", people: "example-owner", agent: "reviewer" });

describe("a new webhook", () => {
  it("starts short: where from, who may, one rule", () => {
    expect(validateDraft(draft())).toEqual({});
    const spec = newWebhookSpec(draft());
    expect(spec).toMatchObject({
      provider: "GitHub",
      signature: { type: "github-hmac-sha256", secretRef: { name: "github-webhook", key: "WEBHOOK_SECRET" } },
      repositories: ["example-owner/app-a", "example-owner/app-b"],
      senders: { logins: ["example-owner"] },
      authors: { logins: ["example-owner"] },
    });
    expect((spec.rules as unknown[]).length).toBe(1);
    expect(spec).not.toHaveProperty("generic");
  });

  it("says what is missing, and a Generic one has no senders", () => {
    expect(Object.keys(validateDraft({ ...draft(), name: "Bad Name", sources: "not a repo", people: "" })).sort()).toEqual(["name", "people", "sources"]);
    const generic = newWebhookSpec({ ...draft(), provider: "Generic", genericEvent: "alert" });
    expect(generic).toMatchObject({ provider: "Generic", generic: { eventName: "alert" }, rules: [{ events: [{ name: "alert" }] }] });
    expect(generic).not.toHaveProperty("senders");
  });
});

describe("editing the form", () => {
  it("keeps every field the form does not know", () => {
    const spec = { ...newWebhookSpec(draft()), futureField: { keep: [1, 2] }, rules: [{ ...(newWebhookSpec(draft()).rules as object[])[0], alsoUnknown: true }] };
    let text = docText("Webhook", "github-reviews", spec);
    text = setAt(text, ["spec", "signature", "secretRef", "key"], "OTHER");
    const back = specOf(text);
    expect(back.ok && back.spec).toMatchObject({ futureField: { keep: [1, 2] }, signature: { secretRef: { key: "OTHER" } }, rules: [{ alsoUnknown: true }] });
  });

  it("changing the provider drops what no longer fits and keeps the rest", () => {
    const spec = newWebhookSpec(draft());
    const plan = retargetOps(spec, "GitLab");
    expect(plan.remove).toContainEqual(["spec", "repositories"]);
    expect(plan.set).toContainEqual([["spec", "signature", "type"], "gitlab-token"]);
    expect(plan.remove).not.toContainEqual(["spec", "senders"]);
  });
});
