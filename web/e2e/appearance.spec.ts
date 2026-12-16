import { expect, test } from "./fixtures";

test("appearance changes theme and seed and keeps them after reload", async ({ page }) => {
  await page.goto("/settings/appearance");
  const root = page.locator("html");
  const primary = () => root.evaluate((el) => el.style.getPropertyValue("--md-sys-color-primary"));
  const first = await primary();
  await page.getByRole("radio", { name: "Dark" }).click();
  await expect(root).toHaveAttribute("data-theme", "dark");
  await page.getByRole("radio", { name: "Plum" }).check({ force: true });
  expect(await primary()).not.toBe(first);
  await page.reload();
  await expect(root).toHaveAttribute("data-theme", "dark");
  await expect(page.getByRole("radio", { name: "Plum" })).toBeChecked();
});
