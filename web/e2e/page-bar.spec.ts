import { expect, test } from "./fixtures";

test("the sentence moves into the top app bar once it has scrolled away (compact and medium)", async ({ page }) => {
  const w = page.viewportSize()!.width;
  test.skip(w >= 840, "compact and medium only");
  await page.goto("/?scenario=calm&clock=frozen");
  const h1 = page.getByRole("heading", { level: 1, name: "Nothing needs you" });
  await expect(h1).toBeVisible();
  await expect(page.getByTestId("bar-sentence")).toHaveCount(0);
  // Make the page long enough to scroll, whatever the dashboard holds.
  await page.evaluate(() => {
    const spacer = document.createElement("div");
    spacer.style.height = "3000px";
    (document.querySelector(".page__body") ?? document.querySelector(".dash__top")?.parentElement)?.append(spacer);
  });
  await page.locator("main").evaluate((el) => el.scrollTo({ top: 600 }));
  const bar = page.getByTestId("bar-sentence");
  await expect(bar).toHaveText("Nothing needs you");
  await expect(bar).toHaveClass(/pane-header__text/);
  await expect(bar.locator(".type-title-large")).toBeVisible();
  // One h1 only: the bar copy is decoration.
  await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
  await page.locator("main").evaluate((el) => el.scrollTo({ top: 0 }));
  await expect(page.getByTestId("bar-sentence")).toHaveCount(0);
});

test("wide windows keep the sentence in the page only", async ({ page }) => {
  test.skip(page.viewportSize()!.width < 840, "expanded and up only");
  await page.goto("/?scenario=calm&clock=frozen");
  await page.evaluate(() => {
    const spacer = document.createElement("div");
    spacer.style.height = "3000px";
    (document.querySelector(".page__body") ?? document.querySelector(".dash__top")?.parentElement)?.append(spacer);
  });
  await page.locator("main").evaluate((el) => el.scrollTo({ top: 600 }));
  await expect(page.getByTestId("bar-sentence")).toHaveCount(0);
});
