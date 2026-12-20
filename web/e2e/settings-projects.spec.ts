import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { alert } from "./webhooks.helpers";

const shot = (page: Page, name: string) => (process.env.E2E_SHOTS ? page.screenshot({ path: `${process.env.E2E_SHOTS}/${name}-${page.viewportSize()!.width}.png`, fullPage: true }) : Promise.resolve(undefined));

async function inside(page: Page, selector: string) {
  const view = page.viewportSize()!;
  for (const box of await page.locator(selector).evaluateAll((els) => els.map((e) => e.getBoundingClientRect().toJSON() as { x: number; right: number }))) {
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.right).toBeLessThanOrEqual(view.width);
  }
}

test.describe("settings projects", () => {
  test("the rows stay in the pane, declared ones read-only, console ones editable @main", async ({ page }) => {
    await page.goto("/settings/projects?clock=frozen");
    await expect(page.getByRole("article", { name: "Default" })).toBeVisible();
    await expect(page.getByRole("article", { name: "Default" }).getByText("Declared in code")).toBeVisible();
    await expect(page.getByRole("article", { name: "Default" }).getByRole("button")).toHaveCount(0);
    await expect(page.getByRole("article", { name: "Trading" }).getByRole("button")).toHaveCount(1);
    await expect(page.getByRole("article", { name: "Live test" }).getByRole("button")).toHaveCount(2);
    await inside(page, ".prj");
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await shot(page, "list");
  });

  test("create, assign an agent, and a refused delete says why @main", async ({ page }) => {
    await page.goto("/settings/projects?clock=frozen");
    await page.getByRole("button", { name: "New project" }).click();
    const dialog = page.getByRole("dialog", { name: "New project" });
    await expect(dialog).toBeVisible();
    await page.getByLabel("Id").fill("blog");
    await page.getByLabel("Title").fill("Blog");
    await page.getByLabel("GitHub repositories").fill("blog-owner/blog");
    await expect(page.getByRole("checkbox", { name: "reviewer (pinned to Trading)" })).toBeDisabled();
    await page.getByRole("checkbox", { name: "researcher", exact: true }).check();
    const box = (await dialog.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width);
    await shot(page, "dialog");
    await page.getByRole("button", { name: "Create", exact: true }).click();
    const blog = page.getByRole("article", { name: "Blog" });
    await expect(blog).toBeVisible();
    await expect(blog.getByText("researcher")).toBeVisible();

    await blog.getByRole("button", { name: "Delete Blog" }).click();
    await alert(page, "Delete Blog?").getByRole("button", { name: "Delete" }).click();
    await expect(alert(page, "Delete Blog?").getByText(/agents are assigned to the project blog/)).toBeVisible();
    await shot(page, "refused");
  });
});
