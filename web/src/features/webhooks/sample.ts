import type { Provider } from "./model";

/** A body to start the test from, with the fields the rules read. Text, not secrets. */
export function samplePayload(provider: Provider, event: string): string {
  if (provider === "GitHub" && event === "issue_comment")
    return JSON.stringify({ action: "created", issue: { number: 7, pull_request: {} }, comment: { id: 5, user: { login: "example-owner" }, body: "A comment" }, repository: { full_name: "example-owner/app-a" }, sender: { login: "example-owner" } }, null, 2);
  if (provider === "GitHub")
    return JSON.stringify(
      { action: "opened", number: 7, pull_request: { number: 7, title: "A change", draft: false, user: { login: "example-owner" }, head: { ref: "feature", sha: "abc1234" }, base: { ref: "main" } }, repository: { full_name: "example-owner/app-a" }, sender: { login: "example-owner" } },
      null,
      2,
    );
  if (provider === "GitLab") return JSON.stringify({ object_kind: event, user: { username: "example-owner" }, project: { id: 1 }, object_attributes: { action: "open", iid: 7 } }, null, 2);
  return JSON.stringify({ incident: { id: "31" }, body: "An example alert" }, null, 2);
}
