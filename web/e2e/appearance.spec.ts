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

test("e-paper contrast is light only, motionless, shadowless and persists", async ({ page }) => {
  await page.goto("/settings/appearance");
  const root = page.locator("html");
  await page.getByRole("radio", { name: "Dark" }).click();
  await expect(root).toHaveAttribute("data-theme", "dark");
  await page.getByRole("radio", { name: "E-paper" }).click();
  await expect(root).toHaveAttribute("data-contrast", "epaper");
  await expect(root).toHaveAttribute("data-theme", "light");
  const button = page.getByRole("radio", { name: "Dark" });
  expect(await button.evaluate((el) => getComputedStyle(el).transitionDuration)).toBe("0s");
  const shadowed = await page.evaluate(
    () => [...document.querySelectorAll("*")].filter((el) => getComputedStyle(el).boxShadow !== "none").length,
  );
  expect(shadowed).toBe(0);
  await page.reload();
  await expect(root).toHaveAttribute("data-contrast", "epaper");
  await expect(page.getByRole("radio", { name: "E-paper" })).toBeChecked();
});
