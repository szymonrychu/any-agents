import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

const pick = async (page: Page, name: string) => {
  const list = page.getByRole("list", { name: "Specification sections" });
  const rail = page.getByRole("button", { name: /Sections of the specification/ }).first();
  const back = page.getByRole("button", { name: "Back to the sections" });
  await expect(list.or(rail).or(back).first()).toBeVisible();
  if (!(await list.isVisible())) await (await rail.isVisible() ? rail : back).click();
  await list.getByRole("link", { name, exact: true }).click();
};

test.describe("specifications", () => {
  test("filter by status, open a spec, read its plan, tasks and open decision @main", async ({ page }) => {
    await page.goto(frozen("/specifications/list"));
    await expect(page.getByRole("link", { name: /session-store/ })).toBeVisible();
    await page.getByRole("combobox", { name: "Status" }).click();
    await page.getByRole("option", { name: "In progress" }).click();
    await expect(page.getByRole("link", { name: /session-store/ })).toHaveCount(0);
    await page.getByRole("link", { name: /queue-limits/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "queue-limits" })).toBeVisible();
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
    await page.getByRole("combobox", { name: "Label" }).click();
    await page.getByRole("option", { name: "usage" }).click();
    await expect(page.getByRole("link", { name: /queue-limits/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /session-store/ })).toBeVisible();
  });

  test("filter by external ref", async ({ page }) => {
    await page.goto(frozen("/specifications/list"));
    await page.getByRole("textbox", { name: "External ref" }).fill("JIRA-77");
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
    await pick(page, "Overview");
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
    const list = page.getByRole("list", { name: "Tasks" });
    await expect(list.getByRole("link", { name: /Add the pool limit field/ })).toBeVisible();
    await page.getByRole("combobox", { name: "Blocked" }).click();
    await page.getByRole("option", { name: "Blocked", exact: true }).click();
    await expect(list.getByRole("link")).toHaveCount(2);
    await expect(list.getByRole("link", { name: /Add the pool limit field/ })).toHaveCount(0);
    await list.getByRole("link", { name: /Show the limit in settings/ }).click();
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
    await page.getByRole("button", { name: "Move retention-policy to" }).click();
    await page.getByRole("menuitem", { name: "Start (in_progress)" }).click();
    await expect(column("In progress")).toContainText("retention-policy");
    await expect(column("Approved")).not.toContainText("retention-policy");
    const transfer = await page.evaluateHandle(() => new DataTransfer());
    await page.getByTestId("spec-card").filter({ hasText: "audit-export" }).dispatchEvent("dragstart", { dataTransfer: transfer });
    await column("Approved").dispatchEvent("drop", { dataTransfer: transfer });
    await expect(page).toHaveURL(/\/specifications\/audit-export\/approvals/);
    await page.goBack();
    await page.getByRole("button", { name: "New specification" }).click();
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
});
