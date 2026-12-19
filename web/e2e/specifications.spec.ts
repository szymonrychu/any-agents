import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

test.describe("specifications", () => {
  test("filter by status, open a spec, read its plan, tasks and open decision @main", async ({ page }) => {
    await page.goto(frozen("/specifications"));
    await expect(page.getByRole("link", { name: /session-store/ })).toBeVisible();
    await page.getByRole("combobox", { name: "Status" }).click();
    await page.getByRole("option", { name: "In progress" }).click();
    await expect(page.getByRole("link", { name: /session-store/ })).toHaveCount(0);
    await page.getByRole("link", { name: /queue-limits/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "queue-limits" })).toBeVisible();
    await expect(page.getByTestId("spec-doc")).toContainText("Cap how many runs a pool takes");
    await expect(page.getByTestId("spec-doc").locator("figure.mermaid svg")).toBeVisible();
    await page.getByRole("tab", { name: "Tasks" }).click();
    await expect(page.getByTestId("spec-tasks").getByRole("heading", { name: "In progress" })).toBeVisible();
    await expect(page.getByTestId("spec-tasks")).toContainText("Enforce the limit in the queue");
    await page.getByRole("tab", { name: "Decisions" }).click();
    await expect(page.getByTestId("spec-decisions").getByRole("listitem").first()).toContainText("Where does the limit apply?");
  });

  test("filter by label", async ({ page }) => {
    await page.goto(frozen("/specifications"));
    await expect(page.getByRole("link", { name: /queue-limits/ })).toBeVisible();
    await page.getByRole("combobox", { name: "Label" }).click();
    await page.getByRole("option", { name: "usage" }).click();
    await expect(page.getByRole("link", { name: /queue-limits/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /session-store/ })).toBeVisible();
  });
});
