import { providerOf } from "./model";

type Obj = Record<string, unknown>;
const isObj = (v: unknown): v is Obj => typeof v === "object" && v !== null && !Array.isArray(v);
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const strs = (v: unknown): string[] => list(v).filter((x): x is string => typeof x === "string");

const DEFAULT_ACTION: Record<string, string> = { pull_request: "opened", issue_comment: "created", pull_request_review: "submitted", pull_request_review_comment: "created", merge_request: "open", note: "created" };

/** A branch name that a pattern (with * and ?) takes. */
const branchFor = (patterns: string[], fallback: string): string => (patterns[0] ?? fallback).replace(/\*+|\?/g, "x");

const loginOf = (a: unknown, fallback: string): string => (isObj(a) ? (strs(a.logins)[0] ?? fallback) : fallback);

/** A first review state the rule takes: allowed ones first, never an excluded one. */
function reviewStateFor(rule: Obj): string {
  const wanted = strs(rule.reviewStates);
  const excluded = strs(rule.excludeReviewStates);
  return wanted[0] ?? ["approved", "commented", "changes_requested"].find((s) => !excluded.includes(s)) ?? "commented";
}

/** The event and a body the first rule takes as it is written: its events and actions, states, branches, fork and draft flags. */
export function sampleFor(spec: Obj): { event: string; payload: string } {
  const provider = providerOf(spec);
  const rule = isObj(list(spec.rules)[0]) ? (list(spec.rules)[0] as Obj) : {};
  const sel = isObj(list(rule.events)[0]) ? (list(rule.events)[0] as Obj) : {};
  const event = typeof sel.name === "string" ? sel.name : provider === "GitLab" ? "merge_request" : provider === "GitHub" ? "pull_request" : "event";
  const action = strs(sel.actions)[0] ?? DEFAULT_ACTION[event] ?? "created";
  const state = strs(rule.states)[0] ?? "open";
  const draft = typeof rule.draft === "boolean" ? rule.draft : false;
  const fork = typeof rule.fork === "boolean" ? rule.fork : false;
  const base = branchFor(strs(rule.baseBranches), "main");
  const head = branchFor(strs(rule.headBranches), "feature");
  const sender = loginOf(spec.senders, "example-owner");
  const author = loginOf(spec.authors, sender);
  const commenter = loginOf(spec.commenters, sender);
  const dump = (v: unknown) => JSON.stringify(v, null, 2);

  if (provider === "GitHub") {
    const repo = strs(spec.repositories)[0] ?? "example-owner/app-a";
    const pr = {
      number: 7,
      title: "A change",
      body: "What changed",
      state: state === "merged" ? "closed" : state,
      merged: state === "merged",
      draft,
      user: { login: author },
      head: { ref: head, sha: "abc1234", repo: { full_name: fork ? "example-fork/app-a" : repo } },
      base: { ref: base },
    };
    const common = { action, repository: { full_name: repo }, sender: { login: sender } };
    if (event === "issue_comment") return { event, payload: dump({ ...common, issue: { number: 7, title: pr.title, state: pr.state, user: pr.user, pull_request: {} }, comment: { id: 5, user: { login: commenter }, body: "A comment" } }) };
    if (event === "pull_request_review") return { event, payload: dump({ ...common, pull_request: pr, review: { id: 5, state: reviewStateFor(rule), user: { login: commenter }, body: "A comment" } }) };
    if (event === "pull_request_review_comment") return { event, payload: dump({ ...common, pull_request: pr, comment: { id: 5, user: { login: commenter }, body: "A comment" } }) };
    return { event, payload: dump({ ...common, number: 7, pull_request: pr }) };
  }
  if (provider === "GitLab") {
    const project = isObj(list(spec.projects)[0]) ? Number((list(spec.projects)[0] as Obj).id) || 1 : 1;
    const mr = { iid: 7, title: "A change", description: "What changed", state: state === "open" ? "opened" : state, draft, source_branch: head, target_branch: base, author_id: 3, source_project_id: fork ? project + 1 : project, target_project_id: project };
    if (event === "note") return { event, payload: dump({ object_kind: "note", user: { username: commenter, id: 3 }, project: { id: project }, object_attributes: { id: 5, note: "A comment", noteable_type: "MergeRequest", author_id: 3 }, merge_request: mr }) };
    return { event, payload: dump({ object_kind: "merge_request", user: { username: sender, id: 3 }, project: { id: project }, object_attributes: { ...mr, action } }) };
  }
  return { event, payload: dump({ incident: { id: "31" }, body: "An example alert" }) };
}
