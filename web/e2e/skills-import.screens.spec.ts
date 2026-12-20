import { mkdirSync } from "node:fs";
import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

const OUT = process.env.IMPORT_SCREENS_DIR;

test.skip(!OUT, "set IMPORT_SCREENS_DIR to write the review screenshots");
test.beforeEach(() => {
  test.skip(!["desktop-1440", "phone-390"].includes(test.info().project.name), "desktop and phone only");
});
test.beforeAll(() => mkdirSync(OUT!, { recursive: true }));

test("import dialog screens", async ({ page }, info) => {
  const vp = info.project.name === "desktop-1440" ? "desktop-1440" : "phone-390";
  await page.goto(frozen("/skills/list"));
  await page.getByRole("button", { name: "Import skills" }).click();
  await page.getByRole("textbox", { name: "Repository" }).fill("example-org/agent-plugins");
  await page.getByRole("button", { name: "Scan" }).click();
  await expect(page.getByTestId("scan-result")).toBeVisible();
  await page.locator(".skl-group__head [aria-expanded=false]").first().click();
  await page.waitForTimeout(300);
  await page.screenshot({ path: `${OUT}/import-scan-${vp}.png` });

  for (let i = 0; i < 2; i++) await page.locator(".skl-group__head [aria-expanded=false]").first().click();
  await page.getByRole("checkbox", { name: "pstack (2)", exact: true }).check();
  await page.locator('.skl-irow[data-path="harness/pstack/claude-code/skills/review"] >> role=checkbox').check();
  await page.waitForTimeout(300);
  await page.screenshot({ path: `${OUT}/import-picked-${vp}.png` });

  await page.getByTestId("import-why").click();
  await page.locator('.skl-irow[data-path="harness/pstack/claude-code/skills/review"]').getByRole("textbox", { name: "New name" }).fill("review-claude-code");
  await page.getByRole("button", { name: /^Import \d+$/ }).click();
  await expect(page.getByTestId("import-result")).toBeVisible();
  await page.waitForTimeout(300);
  await page.screenshot({ path: `${OUT}/import-result-${vp}.png` });
});
