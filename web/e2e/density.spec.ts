import { expect, test } from "./fixtures";

const SIZES = [
  { width: 360, height: 800 },
  { width: 768, height: 1024 },
  { width: 1280, height: 800 },
];
const SPACES = ["/", "/agents", "/queue", "/webhooks", "/schedules", "/rag", "/skills", "/plugins", "/specifications", "/settings"];
const ROW_CEILING = 72;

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
      expect(box?.height ?? Infinity).toBeLessThanOrEqual(ROW_CEILING);
    });
  });
}
