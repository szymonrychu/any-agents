import { expect, test } from "./fixtures";
import { chooseProject, compact, frozen, projectTrigger as trigger } from "./webhooks.helpers";

test("the switcher sits on the grid of the rail and of the top bar", async ({ page }) => {
  await page.goto(frozen("/"));
  const box = await trigger(page).boundingBox();
  const view = page.viewportSize()!;
  expect(box).not.toBeNull();
  expect(box!.x).toBeGreaterThanOrEqual(0);
  expect(box!.y).toBeGreaterThanOrEqual(0);
  expect(box!.x + box!.width).toBeLessThanOrEqual(view.width);
  if (compact(page)) {
    const menu = await page.getByRole("button", { name: "Open navigation" }).boundingBox();
    expect(box!.x).toBeGreaterThan(menu!.x + menu!.width);
    expect(box!.height).toBeLessThanOrEqual(56);
    return;
  }
  const rail = (await page.getByRole("navigation", { name: "Main" }).boundingBox())!;
  const next = (await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Dashboard" }).boundingBox())!;
  expect(box!.x).toBeGreaterThanOrEqual(rail.x);
  expect(box!.x + box!.width).toBeLessThanOrEqual(rail.x + rail.width);
  expect(box!.y + box!.height).toBeLessThanOrEqual(next.y + 1);
  expect(Math.abs(box!.x + box!.width / 2 - (next.x + next.width / 2))).toBeLessThanOrEqual(2);
});

test("Global lists the global agents and their sessions with the binding, and the data pages ask for a project", async ({ page }) => {
  await page.goto(frozen("/"));
  await chooseProject(page, "Global");
  await expect(page.getByRole("heading", { level: 1, name: "Global" })).toBeVisible();
  await expect(page.getByText("Bound to trading")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.goto(frozen("/rag"));
  await expect(page.getByText(/^Pick a project to see RAG/)).toBeVisible();
  await chooseProject(page, "Default");
  await expect(page.getByText(/^Pick a project to see RAG/)).toHaveCount(0);
});
