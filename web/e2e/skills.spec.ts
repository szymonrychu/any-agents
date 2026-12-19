import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

test.describe("skills", () => {
  test("scan a repository, import two skills, add one to a template @main", async ({ page }) => {
    await page.goto(frozen("/skills"));
    await page.getByRole("button", { name: "Import skills" }).click();
    await expect(page.getByRole("dialog", { name: "Import skills" })).toBeVisible();
    await page.getByRole("textbox", { name: "Repository" }).fill("example-org/agent-skills");
    await page.getByRole("button", { name: "Scan" }).click();
    await expect(page.getByTestId("scan-result")).toContainText("triage-alert");
    await expect(page.getByRole("checkbox", { name: "triage-alert" })).toBeDisabled();
    await page.getByRole("checkbox", { name: "lint-values" }).check();
    await page.getByRole("checkbox", { name: "summarise-findings" }).check();
    await page.getByRole("button", { name: "Import", exact: true }).click();
    await expect(page.getByTestId("import-result")).toContainText("lint-values: imported");
    await page.getByRole("button", { name: "Close" }).click();
    await page.getByRole("link", { name: "lint-values" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "lint-values" })).toBeVisible();
    await page.getByRole("button", { name: "Add to template" }).click();
    await page.getByRole("combobox", { name: "Template" }).click();
    await page.getByRole("option", { name: "coder" }).click();
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.getByTestId("snackbar-live")).toContainText("Added to coder");
  });

  test("picks a tenant when several are granted", async ({ page }) => {
    await page.goto(frozen("/skills"));
    await expect(page.getByRole("combobox", { name: "Tenant" })).toContainText("default");
    await expect(page.getByRole("link", { name: "review-diff" })).toBeVisible();
    await page.getByRole("combobox", { name: "Tenant" }).click();
    await page.getByRole("option", { name: "live-test" }).click();
    await expect(page.getByRole("link", { name: "live-probe" })).toBeVisible();
    await expect(page.getByRole("link", { name: "review-diff" })).toHaveCount(0);
  });
});
