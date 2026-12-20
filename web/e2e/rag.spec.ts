import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { frozen, inLane } from "./webhooks.helpers";

const hitOf = (page: Page, path: string) => page.getByTestId("rag-search-hit").filter({ has: page.getByRole("heading", { name: `runbooks/${path}` }) });

test.describe("rag", () => {
  test("search a phrase, open the document and follow a link @main", async ({ page }) => {
    await page.goto(frozen("/rag/search"));
    await page.getByRole("searchbox", { name: "Search documents" }).fill("pool quota");
    await hitOf(page, "queue/stuck-runs.md").getByRole("heading").getByRole("link").click();
    await expect(page.getByRole("heading", { level: 1, name: "queue/stuck-runs.md" })).toBeVisible();
    await expect(page.getByTestId("rag-document")).toContainText("then the queue limits");
    await page.getByTestId("rag-links").getByRole("link", { name: /queue\/quota\.md/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "queue/quota.md" })).toBeVisible();
    await expect(page.getByTestId("rag-document")).toContainText("A pool stops taking runs");
  });

  test("search shows methods, via and related", async ({ page }) => {
    await page.goto(frozen("/rag/search"));
    await page.getByRole("searchbox", { name: "Search documents" }).fill("pool quota");
    const hit = hitOf(page, "queue/stuck-runs.md");
    await expect(hit).toContainText("Score 0.90, via vector, lexical");
    await expect(hit).toContainText("Stuck runs");
    await expect(hit.locator("mark")).toHaveText("pool quota");
    await expect(hit.getByRole("list", { name: "Related documents" }).getByRole("listitem")).toHaveCount(4);
    await hit.getByRole("button", { name: "1 more" }).click();
    await expect(hit.getByRole("list", { name: "More related documents" })).toBeVisible();
    await page.getByRole("button", { name: "lexical" }).click();
    await expect(hit).toContainText("via vector");
    await expect(hit).not.toContainText("lexical");
    await page.getByRole("button", { name: "Show as graph" }).click();
    await expect(page).toHaveURL(/\/rag\?q=pool\+quota/);
  });

  test("graph map and preview", async ({ page }) => {
    await page.goto(frozen("/rag"));
    const graph = page.getByRole("img", { name: "Document graph" });
    await expect(graph).toBeVisible();
    await expect(page.getByRole("group", { name: "Legend" }).getByRole("button", { name: /runbooks/ })).toBeVisible();
    await expect(page.getByRole("group", { name: "Legend" }).getByRole("button", { name: /decisions/ })).toBeVisible();
    const height = await page.evaluate(() => document.documentElement.scrollHeight);
    await page.getByRole("searchbox", { name: "Find in graph" }).fill("queue/quota.md");
    await page.getByRole("searchbox", { name: "Find in graph" }).press("Enter");
    const dialog = page.getByRole("dialog", { name: "Document preview" });
    await expect(dialog).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(height);
    const preview = page.getByTestId("rag-graph-preview");
    await expect(preview.getByRole("heading", { name: "runbooks/queue/quota.md" })).toBeVisible();
    await expect(preview).toContainText("A pool stops taking runs");
    await expect(preview).toContainText("owner");
    await expect(preview.getByRole("list", { name: "Linked from" })).toBeVisible();
    await expect(preview.getByRole("list", { name: "Similar documents" })).toBeVisible();
    await page.getByRole("button", { name: "Close" }).click();
    await expect(dialog).toBeHidden();
    await page.getByRole("searchbox", { name: "Find in graph" }).press("Enter");
    await expect(dialog).toBeVisible();
    await preview.getByRole("link", { name: "Open document" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "queue/quota.md" })).toBeVisible();
  });

  test("the graph goes fullscreen and Escape leaves it", async ({ page }) => {
    await page.goto(frozen("/rag"));
    const graph = page.getByRole("img", { name: "Document graph" });
    await expect(graph).toBeVisible();
    const toggle = page.getByRole("button", { name: "Fullscreen" });
    await expect(toggle).toHaveAttribute("aria-pressed", "false");
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-pressed", "true");
    const view = page.viewportSize()!;
    await expect.poll(async () => (await graph.boundingBox())!.width).toBeGreaterThanOrEqual(view.width - 1);
    await expect.poll(async () => (await graph.boundingBox())!.height).toBeGreaterThanOrEqual(view.height * 0.7);
    await page.keyboard.press("Escape");
    await expect(toggle).toHaveAttribute("aria-pressed", "false");
  });

  test("the graph refits when its container is resized", async ({ page }) => {
    await page.goto(frozen("/rag"));
    await expect(page.getByRole("img", { name: "Document graph" })).toBeVisible();
    await page.setViewportSize({ width: 360, height: 400 });
    await expect
      .poll(() =>
        page.evaluate(() => {
          let x0 = Infinity;
          let y0 = Infinity;
          let x1 = -1;
          let y1 = -1;
          let w = 0;
          let h = 0;
          for (const c of document.querySelectorAll<HTMLCanvasElement>('[aria-label="Document graph"] canvas')) {
            const ctx = c.getContext("2d");
            if (!ctx || !c.width) continue;
            w = c.width;
            h = c.height;
            const d = ctx.getImageData(0, 0, c.width, c.height).data;
            for (let i = 3; i < d.length; i += 4) {
              if (!d[i]) continue;
              const p = (i - 3) / 4;
              x0 = Math.min(x0, p % c.width);
              x1 = Math.max(x1, p % c.width);
              y0 = Math.min(y0, Math.floor(p / c.width));
              y1 = Math.max(y1, Math.floor(p / c.width));
            }
          }
          return x1 >= 0 && x0 > 0 && y0 > 0 && x1 < w - 1 && y1 < h - 1;
        }),
      )
      .toBe(true);
  });

  test("document line view marks the chunk", async ({ page }) => {
    await page.goto(frozen("/rag/search"));
    await page.getByRole("searchbox", { name: "Search documents" }).fill("pool quota");
    await hitOf(page, "queue/stuck-runs.md").getByRole("heading").getByRole("link").click();
    await expect(page.getByTestId("rag-hit")).toContainText("When a run waits too long");
    await expect(page.getByTestId("rag-line-hit")).toHaveCount(1);
    await expect(page.getByTestId("rag-line-hit")).toContainText("When a run waits too long");
    await expect(page.getByTestId("rag-document").getByRole("listitem")).toHaveCount(6);
    const details = page.getByTestId("rag-details");
    await expect(details).toContainText("Version");
    await expect(details).toContainText("ready");
    await expect(details).toContainText("ops");
    await expect(page.getByTestId("rag-front-matter")).toContainText("on-call");
    await expect(page.getByRole("list", { name: "This document links to" })).toContainText("queue/quota.md");
    await expect(page.getByRole("list", { name: "Linked from" })).toContainText("decisions/adr/0007-session-store.md");
    await page.getByTestId("rag-meta").getByRole("link", { name: "platform" }).click();
    await expect(page).toHaveURL(/\/rag\/meta\?key=owner&value=platform/);
    await expect(page.getByTestId("rag-meta-results")).toContainText("runbooks/queue/quota.md");
  });

  test("a collection and a job open beside their list lane with the item marked", async ({ page }) => {
    await page.goto(frozen("/rag/collections"));
    const collections = page.getByRole("navigation", { name: "Collections", exact: true });
    await collections.getByRole("link", { name: "runbooks", exact: true }).click();
    await expect(page.getByTestId("rag-collection")).toBeVisible();
    await inLane(page, collections);
    await expect(collections.getByRole("link", { name: "runbooks", exact: true })).toHaveAttribute("aria-current", "page");
    await page.goto(frozen("/rag/jobs"));
    const jobs = page.getByRole("navigation", { name: "Jobs", exact: true });
    await jobs.getByRole("link", { name: /job-3/ }).click();
    await expect(page.getByTestId("rag-job")).toBeVisible();
    await inLane(page, jobs);
    await expect(jobs.getByRole("link", { name: /job-3/ })).toHaveAttribute("aria-current", "page");
    await jobs.getByRole("button", { name: /^Filter/ }).click();
    await page.getByRole("menuitem", { name: "queued" }).click();
    await expect(jobs.getByRole("link", { name: /job-3/ })).toHaveCount(0);
    await expect(jobs.getByRole("button", { name: "Filter, 1 active" })).toBeVisible();
  });

  test("jobs list and detail", async ({ page }) => {
    await page.goto(frozen("/rag/jobs"));
    await page.getByRole("link", { name: /job-3/ }).click();
    const job = page.getByTestId("rag-job");
    await expect(job).toContainText("running");
    await expect(job).toContainText("Attempts2");
    await expect(job).toContainText("embedding service timed out");
  });
  test("upload leads to its job", async ({ page }) => {
    await page.goto(frozen("/rag/collections/runbooks"));
    await page.getByLabel("Upload documents").setInputFiles([
      { name: "ops/one.md", mimeType: "text/markdown", buffer: Buffer.from("# One\n") },
      { name: "ops/two.md", mimeType: "text/markdown", buffer: Buffer.from("# Two\n") },
    ]);
    await expect(page).toHaveURL(/\/rag\/jobs\?status=queued/);
    await expect(page.getByRole("navigation", { name: "Jobs", exact: true }).getByRole("link")).toHaveCount(2);
  });

  test("meta, link and delete", async ({ page }) => {
    await page.goto(frozen("/rag/runbooks/queue/retries.md"));
    await page.getByRole("textbox", { name: "Meta key" }).fill("owner");
    await page.getByRole("textbox", { name: "Meta value" }).fill("ops");
    await page.getByRole("button", { name: "Set meta" }).click();
    await expect(page.getByTestId("rag-meta")).toContainText("owner");
    await page.getByRole("textbox", { name: "Link target" }).fill("runbooks/queue/quota.md");
    await page.getByRole("button", { name: "Add link" }).click();
    await expect(page.getByRole("list", { name: "This document links to" })).toContainText("queue/quota.md");
    await page.getByRole("button", { name: "Delete document" }).click();
    await expect(page.getByRole("alertdialog", { name: "Delete queue/retries.md?" })).toBeVisible();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(page).toHaveURL(/\/rag\/collections\/runbooks$/);
    await page.goto(frozen("/rag/decisions/adr/0007-session-store.md"));
    await page.getByRole("button", { name: "Delete document" }).click();
    await expect(page.getByRole("alertdialog", { name: "Delete adr/0007-session-store.md?" })).toBeVisible();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(page.getByRole("group", { name: "Notification" })).toContainText("You are not in a write group for decisions.");
  });

  test("the sections are a lane of icon tiles and the current one is marked", async ({ page }) => {
    await page.goto(frozen("/rag"));
    const lane = page.getByRole("navigation", { name: "RAG sections" });
    await inLane(page, lane);
    for (const name of ["Graph", "Search", "Collections", "Meta", "Jobs"]) await expect(lane.getByRole("link", { name, exact: true })).toBeVisible();
    await expect(lane.getByRole("link", { name: "Graph", exact: true })).toHaveAttribute("aria-current", "page");
    await lane.getByRole("link", { name: "Meta", exact: true }).click();
    await expect(page).toHaveURL(/\/rag\/meta/);
    await inLane(page, lane);
    await expect(lane.getByRole("link", { name: "Meta", exact: true })).toHaveAttribute("aria-current", "page");
    await expect(lane.getByRole("link", { name: "Graph", exact: true })).not.toHaveAttribute("aria-current", "page");
    await expect(page.getByRole("tab")).toHaveCount(0);
  });

  test("rag and skills open on a lane of sections with the graph filling the detail", async ({ page }) => {
    for (const size of [{ width: 1440, height: 900 }, { width: 375, height: 812 }]) {
      await page.setViewportSize(size);
      for (const path of ["/rag", "/skills"]) {
        await page.goto(frozen(path));
        const where = `${path} at ${size.width}`;
        if (size.width >= 600) await expect(page.getByRole("navigation", { name: path === "/rag" ? "RAG sections" : "Skills sections" }).getByRole("link", { name: "Graph", exact: true })).toHaveAttribute("aria-current", "page");
        const stage = page.locator(".ui-graph__stage");
        await expect(stage).toBeVisible();
        const client = await page.evaluate(() => document.documentElement.clientWidth);
        const margin = await page.evaluate(() => parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--app-margin")) * parseFloat(getComputedStyle(document.documentElement).fontSize));
        const panel = (await page.locator(".tab-panel").boundingBox())!;
        const box = (await stage.boundingBox())!;
        expect(panel.x + panel.width, where).toBeGreaterThanOrEqual(client - margin - 1);
        expect(box.x, where).toBeCloseTo(panel.x + margin, 0);
        expect(box.x + box.width, where).toBeCloseTo(panel.x + panel.width - margin, 0);
        expect(box.y + box.height, where).toBeGreaterThan(panel.y + panel.height * 0.6);
        expect(await page.evaluate(() => document.documentElement.scrollWidth), where).toBeLessThanOrEqual(client);
      }
    }
  });
});
