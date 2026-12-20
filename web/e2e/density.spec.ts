import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";

const SIZES = [
  { width: 360, height: 800 },
  { width: 768, height: 1024 },
  { width: 1280, height: 800 },
];
const SPACES = ["/", "/agents", "/queue", "/webhooks", "/schedules", "/rag", "/skills", "/plugins", "/specifications", "/settings"];
const FINE = { project: "desktop-1440", button: 28, field: 44, twoLine: 60 };
const COARSE = { project: "phone-390", button: 32, field: 48, twoLine: 64 };

for (const size of SIZES) {
  test.describe(`${size.width}x${size.height}`, () => {
    test.use({ viewport: size });
    for (const route of SPACES) {
      test(`${route} fits the width`, async ({ page }) => {
        await page.goto(route);
        await expect(page.locator("h1").first()).toBeVisible();
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        expect(overflow).toBeLessThanOrEqual(0);
      });
    }
    test("an agent tile is a whole number of lane rows", async ({ page }) => {
      await page.goto("/agents");
      const tile = page.getByRole("navigation", { name: "Agents list" }).getByRole("link").first();
      await expect(tile).toBeVisible();
      const [height, unit] = await tile.evaluate((el) => [el.getBoundingClientRect().height, parseFloat(getComputedStyle(el).minHeight)] as const);
      expect(Math.abs(height / unit - Math.round(height / unit))).toBeLessThan(0.02);
    });
  });
}

for (const t of [FINE, COARSE]) {
  test.describe(`density on ${t.project}`, () => {
    test.beforeEach(() => {
      test.skip(test.info().project.name !== t.project, "measured on one project per pointer kind");
    });

    const height = (page: Page, selector: string) =>
      page.locator(selector).first().evaluate((el) => Math.round(el.getBoundingClientRect().height * 10) / 10);

    test("body text is 14 on 20", async ({ page }) => {
      await page.goto("/settings/appearance");
      const font = await page.evaluate(() => {
        const s = getComputedStyle(document.body);
        return [s.fontSize, s.lineHeight];
      });
      expect(font).toEqual(["14px", "20px"]);
    });

    test("small button and pane header", async ({ page }) => {
      await page.goto("/settings/appearance");
      await expect(page.locator("m3e-button").first()).toBeVisible();
      expect(await height(page, "m3e-button")).toBe(t.button);
      await page.goto("/settings");
      const header = ".pane-header, .shell__top";
      await expect(page.locator(header).first()).toBeVisible();
      expect(await height(page, header)).toBe(48);
    });

    test("text field", async ({ page }) => {
      await page.goto("/rag/meta");
      await expect(page.locator("m3e-form-field:visible").first()).toBeVisible();
      expect(await height(page, "m3e-form-field:visible")).toBe(t.field);
    });

    test("rail tiles have the fixed lane width and whole row heights", async ({ page }) => {
      await page.goto("/settings");
      const tiles = page.getByRole("navigation", { name: "Kinds of settings" }).locator(".rail-tile");
      await expect(tiles.first()).toBeVisible();
      const boxes = await tiles.evaluateAll((els) => els.map((el) => ({ w: Math.round(el.getBoundingClientRect().width), h: Math.round(el.getBoundingClientRect().height) })));
      for (const b of boxes) expect(b.h % 76).toBe(0);
      if ((page.viewportSize()?.width ?? 0) >= 600) for (const b of boxes) expect(b.w).toBe(96);
    });

    test("pane gap", async ({ page }) => {
      await page.goto("/settings");
      const gap = await page.locator(".rail-stack").first().evaluate((el) => getComputedStyle(el).columnGap);
      expect(gap).toBe("8px");
    });
  });
}
