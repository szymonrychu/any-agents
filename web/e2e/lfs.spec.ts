import { REVIEW, SESSION, expect, file, test } from "./review.fixtures";
import type { MockHandle } from "./review.fixtures";

test.describe("large files kept in LFS", () => {
  // Playwright requires the destructuring pattern for the fixtures argument, even when no fixture is used.
  // eslint-disable-next-line no-empty-pattern
  test.beforeEach(({}, testInfo) => {
    test.skip(!["desktop-1440", "phone-390", "webkit-390"].includes(testInfo.project.name), "flows run at 390 and 1440");
  });

  test("show the sizes in place of the diff, also when moved out of LFS", async ({ page }) => {
    await page.goto("/?clock=frozen");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.evaluate(
      ({ id, to }) => {
        (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.sim.addLfsFiles(id);
        history.pushState({}, "", to);
        dispatchEvent(new PopStateEvent("popstate"));
      },
      { id: SESSION, to: REVIEW },
    );
    await expect(page.locator("section.diff-file").first()).toBeVisible();
    const grown = file(page, "assets/registry-dashboard.psd");
    await expect(grown.getByText("12 MB, was 10 MB")).toBeVisible();
    await grown.getByRole("button", { name: "Changes in registry-dashboard.psd" }).click();
    await expect(grown.getByText(/Large file kept in LFS: 12 MB, was 10 MB. Its changes cannot be shown as a diff here./)).toBeVisible();
    await expect(grown.locator("table.diff")).toHaveCount(0);
    await expect(file(page, "assets/registry-backup.bin").getByText("new, 48 MB")).toBeVisible();
    await expect(file(page, "assets/registry-backup.bin").getByText("Binary file")).toHaveCount(0);
    const out = file(page, "docs/logo.svg");
    await expect(out.getByText("moved out of LFS, was 12 MB")).toBeVisible();
    await out.getByRole("button", { name: "Changes in logo.svg" }).click();
    await expect(out.locator("table.diff")).toHaveCount(0);
    await expect(out.getByText(/Its changes cannot be shown as a diff here/)).toBeVisible();
  });
});
