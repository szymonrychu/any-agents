import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

test.describe("plugins", () => {
  test("the list is a lane of tiles with the full name and stays beside the detail", async ({ page }) => {
    test.skip((page.viewportSize()?.width ?? 0) < 600, "a phone shows the list or the detail");
    await page.goto(frozen("/plugins"));
    const lane = page.getByRole("navigation", { name: "Plugins list" });
    const tile = lane.getByRole("link", { name: "review-kit" });
    await expect(tile).toBeVisible();
    await expect(lane.getByRole("button", { name: "Add plugin" })).toBeVisible();
    await tile.click();
    await expect(page).toHaveURL(/\/plugins\/pl-1/);
    await expect(lane).toBeVisible();
    await expect(tile).toHaveAttribute("aria-current", "page");
    await expect(page.getByRole("heading", { level: 1, name: "review-kit" })).toBeVisible();
  });

  test("scan and add shows the plugin with its skills @main", async ({ page }) => {
    await page.goto(frozen("/plugins"));
    await page.getByRole("button", { name: "Add plugin" }).click();
    await expect(page.getByRole("dialog", { name: "Add plugin" })).toBeVisible();
    await page.getByRole("textbox", { name: "Repository" }).fill("https://github.com/example-org/docs-plugins");
    await page.getByRole("button", { name: "Scan" }).click();
    await expect(page.getByTestId("scan-result").getByText("write-page")).toBeVisible();
    await page.getByRole("button", { name: "Add to catalogue" }).click();
    await expect(page).toHaveURL(/\/plugins\/pl-/);
    await expect(page.getByRole("heading", { level: 1, name: "docs-writer" })).toBeVisible();
    await expect(page.getByTestId("plugin-skills").getByRole("listitem")).toHaveText(["write-page", "proofread"]);
  });

  test("delete of a used plugin shows the refusal", async ({ page }) => {
    await page.goto(frozen("/plugins/pl-1"));
    await expect(page.getByTestId("plugin-used-by")).toContainText("implementor");
    await page.getByRole("button", { name: "Delete plugin" }).click();
    await expect(page.getByRole("alertdialog", { name: "Delete review-kit?" })).toBeVisible();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(page.getByRole("alert")).toContainText("implementor");
    await expect(page).toHaveURL(/\/plugins\/pl-1(\?|$)/);
  });

  test("Add to template patches the chosen template", async ({ page }) => {
    await page.goto(frozen("/plugins/pl-2"));
    await expect(page.getByTestId("plugin-used-by")).toContainText("No template or agent uses this plugin");
    await page.getByRole("button", { name: "Add to template" }).click();
    await expect(page.getByRole("dialog", { name: "Add to template" })).toBeVisible();
    await page.getByRole("combobox", { name: "Template" }).click();
    await page.getByRole("option", { name: "coder" }).click();
    await page.getByRole("checkbox", { name: "bump-chart" }).check();
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.getByTestId("plugin-used-by")).toContainText("coder (template)");
  });
});
