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

test("e-paper mode on the agents list: 16px floor, weight 500, no hairlines, inverted selection", async ({ page }) => {
  await page.goto("/settings/appearance");
  await page.getByRole("radio", { name: "E-paper" }).click();
  await page.goto("/agents/sample-1");
  await expect(page.locator(".rail-tile:visible").first()).toBeVisible();
  const offenders = await page.evaluate(() => {
    const out: string[] = [];
    for (const el of document.querySelectorAll("body *")) {
      const s = getComputedStyle(el);
      const name = `${el.tagName.toLowerCase()}.${String(el.className).split(" ")[0] ?? ""}`;
      if (parseFloat(s.fontSize) < 16) out.push(`${name} size ${s.fontSize}`);
      if (Number(s.fontWeight) < 500) out.push(`${name} weight ${s.fontWeight}`);
      for (const side of ["Top", "Right", "Bottom", "Left"] as const) {
        if (s[`border${side}Width` as "borderTopWidth"] === "1px") out.push(`${name} border ${side}`);
      }
    }
    return [...new Set(out)];
  });
  expect(offenders).toEqual([]);
  const selected = page.locator(".rail-tile[aria-current] .rail-tile__pill").first();
  expect(await selected.evaluate((el) => [getComputedStyle(el).backgroundColor, getComputedStyle(el).color])).toEqual([
    "rgb(0, 0, 0)",
    "rgb(255, 255, 255)",
  ]);
  await page.goto("/skills/review-diff?clock=frozen");
  const row = page.locator('m3e-list-action[aria-current="true"]').first();
  await expect(row).toBeVisible();
  expect(await row.evaluate((el) => [getComputedStyle(el).backgroundColor, getComputedStyle(el).color])).toEqual([
    "rgb(0, 0, 0)",
    "rgb(255, 255, 255)",
  ]);
  expect(await row.evaluate((el) => getComputedStyle(el).getPropertyValue("--m3e-list-item-container-color").trim())).toBe("#000000");
});

test("?theme=epaper turns e-paper on, is stored and leaves the address", async ({ page }) => {
  await page.goto("/settings/appearance?theme=epaper");
  await expect(page.locator("html")).toHaveAttribute("data-contrast", "epaper");
  await expect(page).toHaveURL(/\/settings\/appearance$/);
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-contrast", "epaper");
});
