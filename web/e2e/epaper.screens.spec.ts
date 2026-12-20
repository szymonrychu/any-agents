import { mkdirSync } from "node:fs";
import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

const OUT = process.env.EPAPER_SCREENS_DIR;
const SCREENS = [
  { name: "agents-list", path: "/agents", ready: ".rail-tile" },
  { name: "agent-session", path: "/agents/s-history", ready: "[data-testid=transcript], .rail-tile" },
  { name: "skills", path: "/skills", ready: "m3e-list-action" },
  { name: "rag", path: "/rag", ready: "m3e-form-field" },
  { name: "appearance", path: "/settings/appearance", ready: "h1" },
];
const VIEWPORTS = [
  { name: "1440", width: 1440, height: 900 },
  { name: "1240", width: 1240, height: 930 },
];

test.skip(!OUT, "set EPAPER_SCREENS_DIR to write the review screenshots");
test.beforeEach(() => {
  test.skip(test.info().project.name !== "desktop-1440", "one project is enough for the review set");
});
test.beforeAll(() => mkdirSync(OUT!, { recursive: true }));

for (const vp of VIEWPORTS) {
  for (const screen of SCREENS) {
    test(`${screen.name} at ${vp.name}`, async ({ page }) => {
      await page.addInitScript(() => localStorage.setItem("console.theme.v1", JSON.stringify({ contrast: "epaper" })));
      await page.setViewportSize({ width: vp.width, height: vp.height });
      await page.goto(frozen(screen.path));
      await expect(page.locator("html")).toHaveAttribute("data-contrast", "epaper");
      await expect(page.locator(screen.ready).first()).toBeVisible();
      await page.waitForTimeout(300);
      await page.screenshot({ path: `${OUT}/${screen.name}-${vp.name}.png` });
      await page.evaluate(() => (document.documentElement.style.filter = "grayscale(1)"));
      await page.screenshot({ path: `${OUT}/${screen.name}-${vp.name}-grey.png` });
    });
  }
}
