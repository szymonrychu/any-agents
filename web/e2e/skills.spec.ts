import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { mock } from "./mock";
import { alert, chooseProject, compact, frozen, inLane, showLanes } from "./webhooks.helpers";

const list = (page: Page) => page.getByRole("navigation", { name: "Skills", exact: true });
const choose = async (page: Page, menuitem: RegExp | string) => {
  await list(page).getByRole("button", { name: /^Filter/ }).click();
  await page.getByRole("menuitem", { name: menuitem, exact: typeof menuitem === "string" }).click();
};

const sections = (page: Page) => page.getByRole("navigation", { name: "Skill sections", exact: true });
const tab = async (page: Page, name: string) => (await inLane(page, sections(page))).getByRole("link", { name, exact: true }).click();
async function area(page: Page, name: string | RegExp) {
  const lane = page.getByRole("navigation", { name: "Skills sections" });
  if (compact(page)) await inLane(page, lane);
  else if (!(await lane.isVisible())) await showLanes(page);
  await lane.getByRole("link", { name }).click();
}

test.describe("skills", () => {
  test("scan a repository, import two skills, add a published one to a template @main", async ({ page }) => {
    await page.goto(frozen("/skills/list"));
    await page.getByRole("button", { name: "Import skills" }).click();
    await expect(page.getByRole("dialog", { name: "Import skills" })).toBeVisible();
    await page.getByRole("textbox", { name: "Repository" }).fill("example-org/agent-skills");
    await page.getByRole("button", { name: "Scan" }).click();
    await expect(page.getByTestId("scan-result")).toContainText("triage-alert");
    await expect(page.getByRole("checkbox", { name: "triage-alert" })).toBeEnabled();
    await expect(page.getByRole("button", { name: "Import", exact: true })).toBeDisabled();
    await page.getByRole("checkbox", { name: "lint-values" }).check();
    await page.getByRole("checkbox", { name: "summarise-findings" }).check();
    await page.getByRole("button", { name: /^Import 2$/ }).click();
    const result = page.getByTestId("import-result");
    await expect(result).toContainText("Imported 2");
    await expect(page.getByTestId("scan-result")).toHaveCount(0);
    await expect(result.getByRole("link", { name: "lint-values" })).toHaveAttribute("href", "/skills/lint-values");
    await page.getByRole("button", { name: "Scan again" }).click();
    await expect(page.getByTestId("scan-result")).toBeVisible();
    await expect(page.getByTestId("import-result")).toHaveCount(0);
    await page.getByRole("checkbox", { name: "lint-values" }).check();
    await page.getByRole("button", { name: /^Import 1$/ }).click();
    await expect(page.getByTestId("import-result")).toContainText("Updated 1");
    await page.getByRole("button", { name: "Close" }).click();
    await page.getByRole("navigation", { name: "Skills", exact: true }).getByRole("link", { name: "lint-values" }).click();
    await expect(page.locator("h1[data-page-heading]", { hasText: "lint-values" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Add to template" })).toHaveCount(0);
    await page.goto(frozen("/skills/review-diff"));
    await page.getByRole("button", { name: "Add to template" }).click();
    await page.getByRole("checkbox", { name: "coder" }).check();
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.getByRole("list", { name: "Results" })).toContainText("coder: added check-spec, review-diff");
  });

  test("check two skills, add them with their dependencies to two templates at once @main", async ({ page }, info) => {
    await page.goto(frozen("/skills/list"));
    const lane = list(page).first();
    await expect(lane).toBeVisible();
    await lane.getByRole("button", { name: /^Filter/ }).click();
    await page.getByRole("menuitem", { name: "Select skills", exact: true }).click();
    const rows = page.locator(".skl-pick");
    await expect(rows.first()).toBeVisible();
    for (const row of await rows.all()) {
      const name = row.locator(".ui-choice span");
      const box = (await row.getByRole("checkbox").boundingBox())!;
      const text = (await name.boundingBox())!;
      expect(Math.abs(box.y + box.height / 2 - (text.y + text.height / 2)), "checkbox and name share a row").toBeLessThanOrEqual(2);
      expect(await name.evaluate((e) => e.scrollWidth <= e.clientWidth), "name is not clipped").toBe(true);
      expect(text.height, "name stays on one line").toBeLessThan(30);
    }
    await page.getByRole("checkbox", { name: "review-diff" }).check();
    await page.getByRole("checkbox", { name: "bump-chart" }).check();
    await expect(lane.getByText("2 selected")).toBeVisible();
    await lane.getByRole("button", { name: "Add to templates" }).click();
    await expect(page.getByRole("dialog", { name: "Add to templates" })).toBeVisible();
    await expect(page.getByText("Adds 3 skills: review-diff, bump-chart; also adds check-spec (needed by review-diff)")).toBeVisible();
    await page.getByRole("checkbox", { name: "coder" }).check();
    await page.getByRole("checkbox", { name: "local-chat (inline template)" }).check();
    await page.screenshot({ path: info.outputPath("add-dialog.png"), fullPage: true });
    await page.getByRole("button", { name: "Add", exact: true }).click();
    const results = page.getByRole("list", { name: "Results" });
    await expect(results).toContainText("coder: added check-spec, review-diff, bump-chart");
    await expect(results).toContainText("local-chat: added check-spec, review-diff, bump-chart");
    await page.getByRole("button", { name: "Close" }).click();
    await expect(page.getByRole("dialog", { name: "Add to templates" })).toHaveCount(0);
  });

  test("a diagram draws a tool as a rectangle and a skill as a rounded node, and follows a tool rename @main", async ({ page }, info) => {
    await page.goto(frozen("/skills/triage-flow"));
    const figure = page.getByTestId("skill-markdown").locator("figure.mermaid");
    const tool = figure.locator("g.node.tool").first();
    const skill = figure.locator("g.node.skill").first();
    await expect(tool).toBeVisible();
    await expect(skill).toBeVisible();
    const radius = (n: typeof tool) => n.locator("rect").first().evaluate((e) => (e as SVGRectElement).rx.baseVal.value);
    expect(await radius(tool)).toBe(0);
    expect(await radius(skill)).toBeGreaterThan(0);
    await expect(tool).toContainText("session_search");
    await page.screenshot({ path: info.outputPath("diagram.png"), fullPage: true });
    await mock(page, (m) => m.renameSkillTool("any-agents", "session_search", "history_search"));
    await tab(page, "Versions");
    await page.getByRole("button", { name: "Open version 1" }).click();
    await expect(page.getByTestId("skill-version").locator("g.node.tool").first()).toContainText("history_search");
  });

  test("the project is the tenant", async ({ page }) => {
    await page.goto(frozen("/skills/list"));
    await chooseProject(page, "Live test");
    await area(page, "Skills");
    await expect(page.getByRole("link", { name: "live-probe" })).toBeVisible();
    await expect(page.getByRole("link", { name: "review-diff" })).toHaveCount(0);
  });

  test("home, skill tabs and graph", async ({ page }) => {
    await page.goto(frozen("/skills/list"));
    await list(page).getByRole("button", { name: /^Filter/ }).click();
    await expect(page.getByRole("menuitem", { name: "review (2)" })).toBeVisible();
    await expect(page.getByRole("menuitem", { name: "ops (2)" })).toBeVisible();
    await page.getByRole("menuitem", { name: "ops (2)" }).click();
    await expect(page.getByRole("link", { name: "write-runbook" })).toBeVisible();
    await expect(page.getByRole("link", { name: "bump-chart" })).toHaveCount(0);
    await choose(page, "Search");
    await page.getByRole("searchbox", { name: "Search skills" }).fill("runbook");
    await page.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("link", { name: "write-runbook" })).toBeVisible();
    await expect(page.getByRole("link", { name: "review-diff" })).toHaveCount(0);
    await expect(page.getByRole("list", { name: "Latest publishes" })).toContainText("review-diff");
    await page.goto(frozen("/skills/review-diff"));
    await expect(page.getByRole("heading", { level: 1, name: "review-diff" }).first()).toBeVisible();
    await expect(page.getByTestId("skill-markdown")).toContainText("Read the request");
    await tab(page, "Files");
    await page.getByRole("button", { name: "scripts/diff-stats.sh" }).click();
    await expect(page.getByTestId("skill-file")).toContainText("git diff --stat");
    await tab(page, "Versions");
    await page.getByRole("button", { name: "Open version 1" }).click();
    await expect(page.getByTestId("skill-version")).toContainText("Read the request");
    await page.goto(frozen("/skills"));
    await expect(page.getByRole("img", { name: "Skills graph" })).toBeVisible();
    await expect(page.getByRole("group", { name: "Legend" }).getByRole("button", { name: /review/ })).toBeVisible();
    await expect(page.getByRole("group", { name: "Legend" }).getByRole("button", { name: /ops/ })).toBeVisible();
    await page.getByRole("searchbox", { name: "Find in graph" }).fill("triage-alert");
    await page.getByRole("searchbox", { name: "Find in graph" }).press("Enter");
    await expect(page.getByRole("dialog", { name: "Skill preview" })).toBeVisible();
    const preview = page.getByTestId("skills-graph-preview");
    await expect(preview.getByRole("heading", { name: "triage-alert" })).toBeVisible();
    await preview.getByRole("link", { name: "Open skill" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "triage-alert" }).first()).toBeVisible();
  });

  test("a skill shows its sections as a lane and the current one is marked", async ({ page }) => {
    await page.goto(frozen("/skills/review-diff"));
    await inLane(page, sections(page));
    for (const name of ["SKILL.md", "Files", "Versions", "History"]) await expect(sections(page).getByRole("link", { name, exact: true })).toBeVisible();
    await expect(sections(page).getByRole("link", { name: "SKILL.md", exact: true })).toHaveAttribute("aria-current", "page");
    await tab(page, "Files");
    await expect(page).toHaveURL(/\/skills\/review-diff\/files$/);
    await inLane(page, sections(page));
    await expect(sections(page).getByRole("link", { name: "Files", exact: true })).toHaveAttribute("aria-current", "page");
    await expect(sections(page).getByRole("link", { name: "SKILL.md", exact: true })).not.toHaveAttribute("aria-current", "page");
  });

  test("history pages backwards", async ({ page }) => {
    await page.goto(frozen("/skills/history"));
    const rows = page.getByRole("list", { name: "History" }).getByRole("listitem");
    await expect(rows).toHaveCount(20);
    await page.getByRole("button", { name: "Older" }).click();
    await expect(rows).toHaveCount(5);
    await expect(page.getByRole("button", { name: "Older" })).toHaveCount(0);
    await page.getByRole("button", { name: "Newest" }).click();
    await expect(rows).toHaveCount(20);
  });

  test("SKILL.md is rendered as markdown with its diagram @main", async ({ page }) => {
    await page.goto(frozen("/skills/list"));
    await page.getByRole("link", { name: "review-diff" }).click();
    await expect(page.getByTestId("skill-markdown").locator("figure.mermaid svg")).toBeVisible();
  });

  test("a skill opens beside its list lane with the item marked, the Filter tile narrows by category", async ({ page }) => {
    await page.goto(frozen("/skills/list"));
    await choose(page, /^review \(2\)/);
    await expect(list(page).getByRole("button", { name: "Filter, 1 active" })).toBeVisible();
    await expect(list(page).getByRole("link", { name: "bump-chart" })).toHaveCount(0);
    await list(page).getByRole("link", { name: "review-diff" }).click();
    await expect(page.getByTestId("skill-markdown")).toBeVisible();
    await showLanes(page);
    await expect(list(page).getByRole("link", { name: "review-diff" })).toHaveAttribute("aria-current", "page");
    const detail = page.locator(".skl-detail");
    const pane = (await page.locator(".tab-panel").boundingBox())!;
    expect((await detail.boundingBox())!.width).toBeGreaterThanOrEqual(pane.width - 1);
    expect((await page.getByTestId("skill-markdown").boundingBox())!.height).toBeLessThanOrEqual(pane.height);
  });

  test("create, edit a card and save settings", async ({ page }) => {
    await page.goto(frozen("/skills/list"));
    await page.getByRole("button", { name: "New skill" }).click();
    await page.getByRole("textbox", { name: "Name", exact: true }).fill("write-postmortem");
    await page.getByRole("textbox", { name: "Description", exact: true }).fill("Write a postmortem after an incident.");
    await page.getByRole("combobox", { name: "Category" }).last().click();
    await page.getByRole("option", { name: "ops" }).click();
    await page.getByRole("button", { name: "Create skill" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "write-postmortem" }).first()).toBeVisible();
    await tab(page, "Cards");
    await page.getByRole("button", { name: "Add root card" }).click();
    await page.getByRole("textbox", { name: "Card title", exact: true }).fill("Timeline");
    await page.getByRole("textbox", { name: "Card body", exact: true }).fill("List what happened.");
    await page.getByRole("button", { name: "Save card" }).click();
    const cards = page.getByTestId("skill-cards");
    await expect(cards).toContainText("List what happened.");
    await page.getByRole("button", { name: "Actions for Timeline" }).click();
    await page.getByRole("menuitem", { name: "Edit" }).click();
    await page.getByRole("textbox", { name: "Card title", exact: true }).fill("Timeline of events");
    await page.getByRole("button", { name: "Save card" }).click();
    await expect(cards).toContainText("Timeline of events");
    await tab(page, "Settings");
    await page.getByRole("combobox", { name: "Category" }).click();
    await page.getByRole("option", { name: "review" }).click();
    await page.getByRole("button", { name: "Save settings" }).click();
    await tab(page, "SKILL.md");
    await expect(page.locator(".skl-facts")).toContainText("review");
    await page.goto(frozen("/skills/list"));
    await chooseProject(page, "Live test");
    await area(page, "Skills");
    await expect(page.getByRole("link", { name: "live-probe" })).toBeVisible();
    await expect(page.getByRole("button", { name: "New skill" })).toHaveCount(0);
    await page.getByRole("link", { name: "live-probe" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "live-probe" }).first()).toBeVisible();
    await expect(sections(page).getByRole("link", { name: "Cards" })).toHaveCount(0);
    await expect(sections(page).getByRole("link", { name: "Settings" })).toHaveCount(0);
  });

  test("upload a file and publish", async ({ page }) => {
    await page.goto(frozen("/skills/bump-chart"));
    await tab(page, "Files");
    await page.getByRole("textbox", { name: "File path" }).fill("scripts/bump.sh");
    await page.getByLabel("Upload file").setInputFiles({ name: "bump.sh", mimeType: "text/x-shellscript", buffer: Buffer.from("#!/bin/sh\necho bump\n") });
    await expect(page.getByRole("list", { name: "Draft files" })).toContainText("scripts/bump.sh");
    await tab(page, "Changes");
    await expect(page.getByTestId("skill-changes")).toContainText("scripts/bump.sh");
    await page.getByRole("textbox", { name: "Version note" }).fill("add the bump script");
    await page.getByRole("button", { name: "Publish", exact: true }).click();
    await tab(page, "Versions");
    await expect(page.getByRole("list", { name: "Versions" })).toContainText("v2: add the bump script");
  });

  test("delete and undelete", async ({ page }) => {
    await page.goto(frozen("/skills/triage-alert"));
    await tab(page, "Settings");
    await page.getByRole("button", { name: "Delete skill" }).click();
    await alert(page, "Delete triage-alert?").getByRole("button", { name: "Delete" }).click();
    await expect(page).toHaveURL(/\/skills\/list/);
    await expect(page.getByRole("link", { name: "triage-alert" })).toHaveCount(0);
    await area(page, /Deleted$/);
    await page.getByRole("button", { name: "Restore triage-alert" }).click();
    await page.getByRole("button", { name: "Restore skill" }).click();
    await area(page, "Skills");
    await expect(page.getByRole("link", { name: "triage-alert" })).toBeVisible();
  });

  test("single-pane list fills the viewport width", async ({ page }) => {
    for (const size of [{ width: 375, height: 812 }, { width: 820, height: 1180 }]) {
      await page.setViewportSize(size);
      for (const path of ["/skills", "/rag"]) {
        await page.goto(frozen(path));
        const list = page.locator(".tab-panel").first();
        await expect(list).toBeVisible();
        const right = (await list.boundingBox())!.x + (await list.boundingBox())!.width;
        const { client, scroll } = await page.evaluate(() => ({
          client: document.documentElement.clientWidth,
          scroll: document.documentElement.scrollWidth,
        }));
        expect(Math.abs(right - client), `${path} at ${size.width}`).toBeLessThanOrEqual(1);
        expect(scroll).toBeLessThanOrEqual(client);
      }
    }
  });
});

const PLUGIN_SHA = "b3f1c9e2a47d58106fe3a9c2d4b7e815f0a6c3d9";

async function scanPlugins(page: Page) {
  await page.goto(frozen("/skills/list"));
  await page.getByRole("button", { name: "Import skills" }).click();
  await page.getByRole("textbox", { name: "Repository" }).fill("example-org/agent-plugins");
  await page.getByRole("button", { name: "Scan" }).click();
  await expect(page.getByTestId("scan-result")).toBeVisible();
}

const irow = (page: Page, path: string) => page.locator(`.skl-irow[data-path="${path}"]`);

test.describe("skills import dialog", () => {
  test("import dialog shows a scan summary and a category select @main", async ({ page }) => {
    await scanPlugins(page);
    const result = page.getByTestId("scan-result");
    await expect(result.getByText(PLUGIN_SHA, { exact: true })).toHaveCount(0);
    await expect(result.getByRole("link", { name: `commit ${PLUGIN_SHA.slice(0, 7)}` })).toHaveAttribute("href", `https://github.com/example-org/agent-plugins/tree/${PLUGIN_SHA}`);
    await expect(result).toContainText("8 skills found in example-org/agent-plugins at main");
    await expect(page.getByRole("textbox", { name: "Category for new skills" })).toHaveCount(0);
    const category = page.getByRole("combobox", { name: "Category", exact: true });
    await expect(category).toContainText("Plugin folder");
    await category.click();
    await expect(page.getByRole("option", { name: "Proposed by the repository" })).toBeVisible();
    await expect(page.getByRole("option", { name: "review", exact: true })).toBeVisible();
    await page.getByRole("option", { name: "New category..." }).click();
    await expect(page.getByRole("textbox", { name: "New category" })).toHaveCount(1);
  });

  test("import list is grouped, one line per row and blocks duplicates @main", async ({ page }) => {
    await scanPlugins(page);
    const heads = ["pstack (2)", "harness/pstack/claude-code (2)", "tools (2)"];
    for (const h of heads) await expect(page.getByRole("checkbox", { name: h, exact: true })).toBeVisible();
    await expect(page.locator(".skl-irow:visible")).toHaveCount(8);
    await expect(page.locator(".skl-irow:visible")).toHaveCount(8);
    for (const check of await page.locator(".skl-irow input[type=checkbox], .skl-irow m3e-checkbox").all()) expect(await check.evaluate((e) => (e as HTMLInputElement).checked ?? false)).toBe(false);

    const groups = await page.locator(".skl-group").all();
    for (const [i, g] of groups.entries()) {
      const head = (await g.locator(".skl-group__head").boundingBox())!;
      const next = groups[i + 1] ? (await groups[i + 1]!.locator(".skl-group__head").boundingBox())!.y : Infinity;
      for (const r of await g.locator(".skl-irow").all()) {
        const box = (await r.boundingBox())!;
        expect(box.y, "row sits under its header").toBeGreaterThanOrEqual(head.y + head.height - 1);
        expect(box.y, "row sits above the next header").toBeLessThan(next);
      }
    }

    const plugin = page.getByRole("checkbox", { name: "pstack (2)", exact: true });
    await plugin.check();
    await expect(irow(page, "pstack/skills/review").getByRole("checkbox")).toBeChecked();
    await expect(irow(page, "pstack/skills/plan").getByRole("checkbox")).toBeChecked();
    await irow(page, "pstack/skills/plan").getByRole("checkbox").uncheck();
    expect(await plugin.evaluate((e) => (e as HTMLInputElement).indeterminate || e.getAttribute("aria-checked") === "mixed")).toBe(true);
    await plugin.uncheck();
    await expect(irow(page, "tools/review-diff").getByRole("checkbox")).toBeDisabled();
    await expect(irow(page, "tools/cursor-sdk")).toContainText("cursor-sdk");
    await page.getByRole("searchbox", { name: "Search skills" }).fill("cursor-sdk");
    await expect(page.locator(".skl-irow:visible")).toHaveCount(1);
    await page.getByRole("searchbox", { name: "Search skills" }).fill("");
    await expect(irow(page, "tools/review-diff").getByRole("checkbox")).not.toBeChecked();

    for (const r of await page.locator(".skl-irow").all()) {
      const d = r.locator(".skl-irow__desc");
      const { h, lh } = await d.evaluate((e) => ({ h: e.getBoundingClientRect().height, lh: parseFloat(getComputedStyle(e).lineHeight) }));
      expect(h, "description is one line").toBeLessThanOrEqual(lh * 1.6);
      await expect(r.locator(".skl-irow__status:not(.skl-irow__status--tag)")).toHaveText(/^(new|update|unchanged|edited|taken|blocked)$/);
    }
    const long = irow(page, "harness/pstack/claude-code/skills/long-notes");
    expect(await long.locator(".skl-irow__desc").evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
    await long.getByRole("button", { name: "more" }).click();
    const grown = await long.locator(".skl-irow__desc").evaluate((e) => ({ h: e.getBoundingClientRect().height, lh: parseFloat(getComputedStyle(e).lineHeight) }));
    expect(grown.h).toBeGreaterThan(grown.lh * 2);
    await expect(irow(page, "pstack/skills/plan")).toContainText("manual only");
    await expect(irow(page, "tools/format-diff").getByRole("link", { name: "check-spec" })).toHaveAttribute("href", "/skills/check-spec");
    await expect(irow(page, "tools/format-diff")).toContainText("Edited here; importing replaces the edits");

    const search = page.getByRole("searchbox", { name: "Search skills" });
    await search.fill("review");
    const shown = page.locator(".skl-irow:visible");
    expect(await shown.count()).toBeGreaterThanOrEqual(2);
    for (const r of await shown.all()) {
      const text = `${await r.getAttribute("data-path")} ${await r.innerText()}`;
      expect(text.toLowerCase()).toContain("review");
    }
    await page.getByRole("button", { name: "Select all shown" }).click();
    await expect(page.getByRole("button", { name: /^Import \d+$/ })).toBeVisible();
    await page.getByRole("button", { name: "Clear", exact: true }).click();
    await expect(page.getByRole("button", { name: "Import", exact: true })).toBeDisabled();
    await search.fill("");

    const importBtn = page.getByRole("button", { name: /^Import( \d+)?$/ });
    const a = irow(page, "pstack/skills/review");
    const b = irow(page, "harness/pstack/claude-code/skills/review");
    await a.getByRole("checkbox").check();
    await b.getByRole("checkbox").check();
    await expect(b).toContainText("same name as pstack/skills/review");
    await expect(a).toContainText("same name as harness/pstack/claude-code/skills/review");
    await expect(importBtn).toBeDisabled();
    const why = page.getByTestId("import-why");
    await expect(why).toHaveText("Rename 1 duplicate to import");
    await why.click();
    await expect(a.getByRole("textbox", { name: "New name" })).toBeInViewport();
    await page.getByRole("button", { name: "Collapse pstack", exact: true }).click();
    await expect(a).toBeHidden();
    await why.click();
    await expect(a).toBeVisible();
    await page.getByRole("button", { name: "Collapse pstack", exact: true }).click();
    await expect(a).toBeHidden();
    await page.getByRole("button", { name: "Clear", exact: true }).click();
    await page.getByRole("button", { name: "Expand pstack", exact: true }).click();
    await a.getByRole("checkbox").check();
    await b.getByRole("checkbox").check();
    await b.getByRole("textbox", { name: "New name" }).fill("review-claude-code");
    await expect(importBtn).toBeEnabled();
    await expect(why).toHaveCount(0);
    const taken = irow(page, "tools/triage-alert");
    await taken.getByRole("checkbox").check();
    await expect(importBtn).toBeDisabled();
    await expect(why).toHaveText("Rename 1 duplicate to import");
    await taken.getByRole("textbox", { name: "New name" }).fill("triage-alert-2");
    await expect(importBtn).toBeEnabled();
  });

  test("import dialog fits the screen @main", async ({ page }, info) => {
    await scanPlugins(page);
    const vp = page.viewportSize()!;
    const box = (await page.getByRole("dialog", { name: "Import skills" }).boundingBox())!;
    expect(box.width).toBeLessThanOrEqual(vp.width);
    expect(box.height).toBeLessThanOrEqual(vp.height);
    expect(box.x + box.width).toBeLessThanOrEqual(vp.width);
    if (info.project.name === "desktop-1440") expect(box.width).toBeGreaterThanOrEqual(900);
    else expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    await expect(page.getByRole("button", { name: /^Import( \d+)?$/ })).toBeInViewport();
  });

  test("a big scan is quick to pick from @main", async ({ page }, info) => {
    await page.goto(frozen("/skills/list"));
    await page.getByRole("button", { name: "Import skills" }).click();
    await page.getByRole("textbox", { name: "Repository" }).fill("example-org/big-plugins");
    await page.getByRole("button", { name: "Scan" }).click();
    const result = page.getByTestId("scan-result");
    await expect(result).toContainText("160 skills found in example-org/big-plugins at main");
    await expect(result).toContainText("commit 6e5454d");
    await expect(page.getByRole("textbox", { name: "Repository" })).toBeHidden();
    const rows = page.locator(".skl-list__rows");
    const box = (await rows.boundingBox())!;
    const inView = async () => {
      let n = 0;
      for (const r of await page.locator(".skl-irow").all()) {
        const b = await r.boundingBox();
        if (b && b.y >= box.y - 1 && b.y + b.height <= box.y + box.height + 1) n++;
      }
      return n;
    };
    expect(await rows.evaluate((e) => e.scrollHeight > e.clientHeight)).toBe(true);
    await expect(page.getByRole("button", { name: /^Import( \d+)?$/ })).toBeInViewport();
    if (info.project.name === "phone-390") {
      await page.getByRole("button", { name: "Change" }).click();
      await expect(page.getByRole("textbox", { name: "Repository" })).toBeVisible();
      return;
    }
    await page.screenshot({ path: info.outputPath("big-scan.png") });
    expect(await inView()).toBeGreaterThanOrEqual(20);
    const room = await page.evaluate(() => {
      const form = document.querySelector("m3e-dialog .skl-scan")!;
      const top = form.assignedSlot!.parentElement!.getBoundingClientRect().top;
      const field = document.querySelector(".skl-summary m3e-form-field")!;
      return field.shadowRoot!.querySelector(".label")!.getBoundingClientRect().top - top;
    });
    expect(room, "category label sits inside the dialog content").toBeGreaterThanOrEqual(0);

    const importBtn = page.getByRole("button", { name: /^Import( \d+)?$/ });
    await irow(page, "plug-00/skills/skill-4").getByRole("checkbox").check();
    await irow(page, "plug-01/skills/skill-14").click({ modifiers: ["Shift"] });
    await expect(importBtn).toHaveText("Import 9");
    await expect(irow(page, "plug-01/skills/skill-9").getByRole("checkbox")).toBeChecked();
    await expect(irow(page, "plug-01/skills/skill-10").getByRole("checkbox")).not.toBeChecked();
    await page.screenshot({ path: info.outputPath("big-range.png") });
    await irow(page, "plug-00/skills/skill-5").click({ modifiers: ["Shift"] });
    await expect(importBtn).toHaveText("Import 1");
    await irow(page, "plug-01/skills/skill-8").getByRole("checkbox").click({ modifiers: ["Shift"] });
    await expect(importBtn).toHaveText("Import 5");
    await expect(irow(page, "plug-00/skills/skill-7").getByRole("checkbox")).toBeChecked();
    await page.getByRole("button", { name: "Clear", exact: true }).click();
    await irow(page, "plug-00/skills/skill-4").locator(".skl-irow__desc").click();
    await expect(importBtn).toHaveText("Import 1");
    await page.getByRole("button", { name: "Clear", exact: true }).click();

    await page.getByRole("button", { name: "New (96)", exact: true }).click();
    await page.getByRole("button", { name: "Select all shown" }).click();
    await expect(importBtn).toHaveText("Import 96");
    await expect(irow(page, "plug-00/skills/skill-0")).toBeHidden();
    await page.getByRole("button", { name: "Collapse all" }).click();
    await expect(page.locator(".skl-irow:visible")).toHaveCount(96);
    await page.getByRole("button", { name: "New (96)", exact: true }).click();
    await expect(page.locator(".skl-irow:visible")).toHaveCount(0);
    await page.getByRole("button", { name: "Expand all" }).click();
    await expect(page.locator(".skl-irow:visible").first()).toBeVisible();
  });
});
