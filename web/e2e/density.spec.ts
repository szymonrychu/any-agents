import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";

const SIZES = [
  { width: 360, height: 800 },
  { width: 768, height: 1024 },
  { width: 1280, height: 800 },
];
const SPACES = ["/", "/agents", "/queue", "/webhooks", "/schedules", "/rag", "/skills", "/plugins", "/specifications", "/settings"];
const FINE = { project: "desktop-1440", button: 28, field: 44, twoLine: 60, row: 60 };
const COARSE = { project: "phone-390", button: 32, field: 48, twoLine: 64, row: 64 };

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
    test("first agent row is compact", async ({ page }) => {
      await page.goto("/agents");
      const row = page.locator(".agent-row").first();
      await expect(row).toBeVisible();
      const box = await row.boundingBox();
      expect(box?.height ?? Infinity).toBeLessThanOrEqual(size.width < 600 ? COARSE.row : FINE.row);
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

    test("text field and list row", async ({ page }) => {
      await page.goto("/skills");
      await expect(page.locator("m3e-form-field").first()).toBeVisible();
      expect(await height(page, "m3e-form-field")).toBe(t.field);
      await page.goto("/settings");
      await expect(page.locator("m3e-list-action").first()).toBeVisible();
      const rows = await page.locator("m3e-list-action").evaluateAll((els) => els.map((el) => Math.round(el.getBoundingClientRect().height)));
      expect(Math.min(...rows)).toBe(t.twoLine);
    });

    test("pane gap", async ({ page }) => {
      await page.goto("/settings");
      const gap = await page.locator(".rail-stack").first().evaluate((el) => getComputedStyle(el).columnGap);
      expect(gap).toBe("8px");
    });
  });
}

test("rail item is 40 high", async ({ page }, info) => {
  test.skip(info.project.name !== FINE.project, "the rail is on the desktop layout");
  await page.goto("/settings");
  await page.getByRole("button", { name: "Show Navigation" }).click();
  await expect(page.locator("m3e-nav-rail m3e-nav-item").first()).toBeVisible();
  expect(await page.locator("m3e-nav-rail m3e-nav-item").first().evaluate((el) => Math.round(el.getBoundingClientRect().height))).toBe(40);
});
