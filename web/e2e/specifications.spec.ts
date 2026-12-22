import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { compact, frozen, inLane, showLanes, width } from "./webhooks.helpers";

async function fitBoard(page: Page) {
  await expect(page.locator("[data-lane]").first()).toBeVisible();
  const out = page.getByRole("button", { name: "Zoom out" });
  while (await out.isEnabled()) await out.click();
}

async function dragCard(page: Page, name: string, to: Locator, at: "middle" | "top" = "middle") {
  const card = (await page.getByTestId("spec-card").filter({ hasText: name }).boundingBox())!;
  const lane = (await to.boundingBox())!;
  await page.mouse.move(card.x + card.width / 2, card.y + card.height / 2);
  await page.mouse.down();
  await page.mouse.move(card.x + card.width / 2 + 10, card.y + card.height / 2 + 10, { steps: 3 });
  await page.mouse.move(lane.x + lane.width / 2, at === "top" ? lane.y + 1 : lane.y + lane.height / 2, { steps: 8 });
  await page.mouse.up();
}

const section = (page: Page, name: string) => page.getByRole("navigation", { name: "Specification sections", exact: true }).getByRole("link", { name, exact: true });
const pick = async (page: Page, name: string) => (await inLane(page, section(page, name))).click();
const specs = (page: Page) => page.getByRole("navigation", { name: "Specifications", exact: true });
const tasks = (page: Page) => page.getByRole("navigation", { name: "Tasks", exact: true });
const choose = async (lane: Locator, page: Page, menuitem: RegExp | string) => {
  await lane.getByRole("button", { name: /^Filter/ }).click();
  await page.getByRole("menuitem", { name: menuitem, exact: typeof menuitem === "string" }).click();
};

test.describe("specifications", () => {
  test("filter by status, open a spec, read its plan, tasks and open decision @main", async ({ page }) => {
    await page.goto(frozen("/specifications/list"));
    await expect(page.getByRole("link", { name: /session-store/ })).toBeVisible();
    await choose(specs(page), page, "In progress");
    await expect(page.getByRole("link", { name: /session-store/ })).toHaveCount(0);
    await specs(page).getByRole("link", { name: /queue-limits/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "queue-limits" })).toBeVisible();
    await showLanes(page);
    await expect(specs(page).getByRole("link", { name: /queue-limits/ })).toBeVisible();
    await expect(specs(page).getByRole("link", { name: /queue-limits/ })).toHaveAttribute("aria-current", "page");
    await pick(page, "Plan");
    await expect(page.getByTestId("spec-doc")).toContainText("Cap how many runs a pool takes");
    await expect(page.getByTestId("spec-doc").locator("figure.mermaid svg")).toBeVisible();
    await pick(page, "Tasks");
    await expect(page.getByTestId("spec-tasks").getByRole("heading", { name: "In progress" })).toBeVisible();
    await expect(page.getByTestId("spec-tasks")).toContainText("Enforce the limit in the queue");
    await pick(page, "Decisions");
    await expect(page.getByTestId("spec-decisions").getByRole("listitem").first()).toContainText("Where does the limit apply?");
  });

  test("filter by label", async ({ page }) => {
    await page.goto(frozen("/specifications/list"));
    await expect(page.getByRole("link", { name: /queue-limits/ })).toBeVisible();
    await choose(specs(page), page, "usage");
    await expect(page.getByRole("link", { name: /queue-limits/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /session-store/ })).toBeVisible();
  });

  test("filter by external ref", async ({ page }) => {
    await page.goto(frozen("/specifications/list"));
    await choose(specs(page), page, "External ref");
    await page.getByRole("textbox", { name: "External ref" }).fill("JIRA-77");
    await page.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("link", { name: /queue-limits/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /audit-export/ })).toBeVisible();
  });

  test("board columns and review approve", async ({ page }) => {
    await page.goto(frozen("/specifications"));
    for (const name of ["Draft", "In review", "Approved", "In progress", "Done", "Archived"]) await expect(page.getByRole("region", { name, exact: true })).toBeVisible();
    await expect(page.getByRole("region", { name: "In progress", exact: true }).getByRole("progressbar", { name: "queue-limits progress" })).toHaveAttribute("aria-valuenow", "33");
    await page.getByRole("region", { name: "In review", exact: true }).getByRole("link", { name: "Review audit-export" }).click();
    await expect(page).toHaveURL(/\/specifications\/audit-export\/approvals/);
    const approvals = page.getByTestId("spec-approvals");
    await expect(approvals).toContainText("Which events are exported?");
    await page.getByRole("textbox", { name: "Note", exact: true }).fill("Ship it");
    await page.getByRole("button", { name: "Approve", exact: true }).click();
    await expect(approvals).toContainText("Approved by you, Ship it");
    await page.goBack();
    await expect(page.getByRole("region", { name: "Approved", exact: true })).toContainText("audit-export");
    await expect(page.getByRole("region", { name: "In review", exact: true })).not.toContainText("audit-export");
  });

  test("spec page, outline and graph", async ({ page }) => {
    await page.goto(frozen("/specifications/queue-limits"));
    const overview = page.getByTestId("spec-overview");
    for (const name of ["Next step", "Progress", "Blockers", "Approval"]) await expect(overview.getByRole("heading", { name, exact: true })).toBeVisible();
    await expect(overview).toContainText("2 of 6 tasks done");
    await expect(overview).toContainText("No approval yet");
    await pick(page, "Plan");
    await expect(page.getByTestId("spec-outline")).toContainText("One template can starve the rest.");
    await expect(page.getByTestId("spec-doc")).toContainText("Cap how many runs a pool takes");
    await page.getByRole("combobox", { name: "Version" }).click();
    await page.getByRole("option", { name: "Version 1" }).click();
    await expect(page.getByTestId("spec-doc")).toContainText("Draft: limit the runs of a pool.");
    await pick(page, "Research: prior-art");
    await expect(page.getByTestId("spec-outline")).toContainText("Token buckets");
    await expect(page.getByTestId("spec-doc")).toContainText("Leaky buckets cap the rate");
    await page.getByRole("combobox", { name: "Version" }).click();
    await page.getByRole("option", { name: "Version 1" }).click();
    await expect(page.getByTestId("spec-doc")).not.toContainText("Leaky buckets");
    await pick(page, "Graph");
    await expect(page.getByRole("img", { name: "Specification graph" })).toBeVisible();
    await expect(page.getByRole("group", { name: "Legend" })).toBeVisible();
    const row = page.getByRole("table", { name: "Nodes" }).getByRole("row", { name: /T-4/ });
    await expect(row).toContainText("todo");
    await expect(row).toContainText("0 of 1");
    await expect(row).toContainText("T-3");
  });

  test("a specification shows its sections as a lane, documents and approvals keep it", async ({ page }) => {
    await page.goto(frozen("/specifications/queue-limits"));
    await inLane(page, section(page, "Overview"));
    for (const name of ["Overview", "Plan", "Research: prior-art", "Tasks", "Decisions"]) await expect(section(page, name)).toBeVisible();
    await expect(section(page, "Overview")).toHaveAttribute("aria-current", "page");
    await pick(page, "Research: prior-art");
    await inLane(page, section(page, "Overview"));
    await expect(section(page, "Research: prior-art")).toHaveAttribute("aria-current", "page");
    await page.goto(frozen("/specifications/queue-limits/docs/impl_plan"));
    await inLane(page, section(page, "Overview"));
    await expect(section(page, "Implementation")).toHaveAttribute("aria-current", "page");
    await page.goto(frozen("/specifications/audit-export/approvals"));
    await inLane(page, section(page, "Overview"));
    await expect(section(page, "Overview")).toHaveAttribute("aria-current", "page");
    await expect(page.getByTestId("spec-approvals")).toBeVisible();
  });

  test("cards document on a non-latest topic previews its own body", async ({ page }) => {
    await page.goto(frozen("/specifications/queue-limits"));
    await pick(page, "Research: prior-art");
    await expect(page.getByTestId("spec-doc")).toContainText("Leaky buckets cap the rate");
    await expect(page.getByTestId("spec-doc")).not.toContainText("Throughput holds");
    await pick(page, "Research: benchmarks");
    await expect(page.getByTestId("spec-doc")).toContainText("Throughput holds");
  });

  test("tasks filter and detail", async ({ page }) => {
    await page.goto(frozen("/specifications/tasks"));
    const list = tasks(page);
    await expect(list.getByRole("link", { name: /Add the pool limit field/ })).toBeVisible();
    await choose(list, page, "Blocked");
    await expect(list.getByRole("link")).toHaveCount(2);
    await expect(list.getByRole("link", { name: /Add the pool limit field/ })).toHaveCount(0);
    await list.getByRole("link", { name: /Show the limit in settings/ }).click();
    await inLane(page, list);
    await expect(list.getByRole("link", { name: /Show the limit in settings/ })).toHaveAttribute("aria-current", "page");
    const task = page.getByTestId("spec-task");
    await expect(task.getByRole("list", { name: "Blocked by" })).toContainText("T-9");
    await expect(task.getByRole("list", { name: "Depends on" })).toContainText("T-1");
    await expect(task.getByRole("list", { name: "Required by" })).toContainText("T-4");
    await expect(task.getByRole("list", { name: "Part of" })).toContainText("T-12");
    await expect(task.getByRole("list", { name: "Children" })).toContainText("T-10");
  });

  test("history pages forward", async ({ page }) => {
    await page.goto(frozen("/specifications/history"));
    const events = page.getByRole("list", { name: "History" });
    await expect(events.getByRole("listitem")).toHaveCount(50);
    await page.getByRole("button", { name: "Next page" }).click();
    await expect(events.getByRole("listitem")).toHaveCount(10);
    await expect(page.getByRole("button", { name: "Next page" })).toHaveCount(0);
    await page.getByRole("button", { name: "First page" }).click();
    await expect(events.getByRole("listitem")).toHaveCount(50);
  });
  test("board move and new spec", async ({ page }) => {
    await page.goto(frozen("/specifications"));
    const column = (name: string) => page.getByRole("region", { name, exact: true });
    await fitBoard(page);
    await dragCard(page, "retention-policy", column("In progress"));
    await expect(column("In progress")).toContainText("retention-policy");
    await expect(column("Approved")).not.toContainText("retention-policy");
    await dragCard(page, "audit-export", column("Approved"));
    await expect(page).toHaveURL(/\/specifications\/audit-export\/approvals/);
    await page.goBack();
    await (await inLane(page, page.getByRole("button", { name: "New specification" }))).click();
    await page.getByRole("textbox", { name: "Name" }).fill("fresh-spec");
    await page.getByRole("textbox", { name: "Title" }).fill("A fresh spec");
    await page.getByRole("button", { name: "Create specification" }).click();
    await expect(column("Draft")).toContainText("fresh-spec");
    await page.goto(frozen("/specifications/queue-limits"));
    await pick(page, "Plan");
    await page.getByRole("button", { name: "Edit document" }).click();
    await page.getByRole("textbox", { name: "Markdown" }).fill("# Queue limits\n\nRewritten plan.\n");
    await page.getByRole("textbox", { name: "Version note" }).fill("rewrite");
    await page.getByRole("button", { name: "Save version" }).click();
    await expect(page.getByTestId("spec-doc")).toContainText("Rewritten plan.");
    await expect(page.getByRole("combobox", { name: "Version" })).toContainText("Version 3");
  });
  test("outline card add, split and publish", async ({ page }) => {
    await page.goto(frozen("/specifications/queue-limits"));
    await pick(page, "Implementation");
    const outline = page.getByTestId("spec-outline");
    await page.getByRole("button", { name: "Actions for Implementation" }).click();
    await page.getByRole("menuitem", { name: "Add child" }).click();
    await page.getByRole("textbox", { name: "Card title", exact: true }).fill("Alpha");
    await page.getByRole("textbox", { name: "Card body", exact: true }).fill("one two");
    await page.getByRole("button", { name: "Save card" }).click();
    await expect(outline).toContainText("Alpha");
    await page.getByRole("button", { name: "Actions for Alpha" }).click();
    await page.getByRole("menuitem", { name: "Split" }).click();
    await page.getByRole("textbox", { name: "Split at", exact: true }).fill("3");
    await page.getByRole("textbox", { name: "New card title", exact: true }).fill("Beta");
    await page.getByRole("button", { name: "Split card" }).click();
    await expect(outline).toContainText("Beta");
    await expect(outline).toContainText("two");
    await page.getByRole("button", { name: "Publish outline" }).click();
    await page.getByRole("textbox", { name: "Goal", exact: true }).fill("Cap the pool");
    await page.getByRole("textbox", { name: "Architecture", exact: true }).fill("A field and a check");
    await page.getByRole("textbox", { name: "Tech stack", exact: true }).fill("Go");
    await page.getByRole("button", { name: "Publish", exact: true }).click();
    await expect(page.getByRole("combobox", { name: "Version" })).toContainText("Version 2");
  });
  test("task edge and comment", async ({ page }) => {
    await page.goto(frozen("/specifications/tasks/10"));
    const task = page.getByTestId("spec-task");
    await expect(task.getByRole("list", { name: "Part of" })).toContainText("T-3");
    await expect(task.getByRole("list", { name: "Blocked by" })).toHaveCount(0);
    await page.getByRole("textbox", { name: "Target ref" }).fill("T-9");
    await page.getByRole("button", { name: "Add edge" }).click();
    await expect(task.getByRole("list", { name: "Blocked by" })).toContainText("T-9");
    await page.goto(frozen("/specifications/queue-limits"));
    await pick(page, "Comments");
    await page.getByRole("textbox", { name: "Comment", exact: true }).fill("Ship the limit first");
    await page.getByRole("button", { name: "Post comment" }).click();
    await expect(page.getByRole("list", { name: "Comments" })).toContainText("Ship the limit first");
  });

  test("board lanes sit side by side, cards have no move menu", async ({ page }) => {
    await page.goto(frozen("/specifications"));
    await expect(page.locator("[data-lane]")).toHaveCount(6);
    await expect.poll(() => page.locator("[data-lane]").evaluateAll((els) => new Set(els.map((e) => Math.round(e.getBoundingClientRect().top))).size)).toBe(1);
    await expect(page.getByRole("button", { name: /^Move .* to$/ })).toHaveCount(0);
  });

  test("board drag inside a lane reorders by priority", async ({ page }) => {
    await page.goto(frozen("/specifications"));
    const draft = page.getByRole("region", { name: "Draft", exact: true });
    await (await inLane(page, page.getByRole("button", { name: "New specification" }))).click();
    await page.getByRole("textbox", { name: "Name" }).fill("fresh-spec");
    await page.getByRole("textbox", { name: "Title" }).fill("A fresh spec");
    await page.getByRole("button", { name: "Create specification" }).click();
    await expect(draft.getByTestId("spec-card")).toHaveText([/plugin-catalogue/, /fresh-spec/]);
    await fitBoard(page);
    await dragCard(page, "fresh-spec", draft, "top");
    await expect(draft.getByTestId("spec-card")).toHaveText([/fresh-spec/, /plugin-catalogue/]);
    await page.getByTestId("spec-card").filter({ hasText: "fresh-spec" }).focus();
    await page.keyboard.press("Alt+ArrowDown");
    await expect(draft.getByTestId("spec-card")).toHaveText([/plugin-catalogue/, /fresh-spec/]);
    await expect(draft.getByTestId("spec-card").filter({ hasText: "fresh-spec" })).toBeFocused();
  });

  test("the decision tree: tree on tablet and desktop, a wizard on a phone, locked stay visible", async ({ page }) => {
    await page.goto(frozen("/specifications/queue-limits/approvals"));
    if (compact(page)) {
      await expect(page.getByRole("region", { name: "Locked questions" })).toContainText("Unlocks when decision 12 is answered: Per pool");
      await page.getByRole("button", { name: "Whole tree" }).click();
    }
    const tree = page.getByRole("tree", { name: "Decision tree" });
    await expect(tree.getByRole("treeitem")).toHaveCount(4);
    await expect(tree.getByText("Follow-up of decision 12: Per pool")).toBeVisible();
    await expect(tree.getByText("Locked")).toHaveCount(2);
    if (width(page) >= 1200) await expect(page.getByRole("button", { name: "Graph" })).toBeVisible();
    else await expect(page.getByRole("button", { name: "Graph" })).toHaveCount(0);
    await expect(tree.getByRole("button")).toHaveCount(0);
    await page.getByRole("button", { name: "Choose Per pool" }).click();
    await expect(tree.getByText("Locked")).toHaveCount(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await page.goto(frozen("/specifications/audit-export/approvals"));
    if (compact(page)) await page.getByRole("button", { name: "Whole tree" }).click();
    await page.getByRole("treeitem", { name: /Which file format/ }).click();
    await expect(page.getByRole("button", { name: "Change answer" })).toBeVisible();
  });
});
