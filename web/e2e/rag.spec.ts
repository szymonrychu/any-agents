import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

test.describe("rag", () => {
  test("search a phrase, open the document and follow a link @main", async ({ page }) => {
    await page.goto(frozen("/rag"));
    await page.getByRole("searchbox", { name: "Search documents" }).fill("pool quota");
    const hit = page.getByRole("link", { name: /stuck-runs/ });
    await expect(hit).toHaveAccessibleName(/runbooks\/queue\/stuck-runs\.md/);
    await hit.click();
    await expect(page.getByRole("heading", { level: 1, name: "queue/stuck-runs.md" })).toBeVisible();
    await expect(page.getByTestId("rag-document")).toContainText("check the pool quota first");
    await page.getByTestId("rag-links").getByRole("link", { name: /queue\/quota\.md/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "queue/quota.md" })).toBeVisible();
    await expect(page.getByTestId("rag-document")).toContainText("A pool stops taking runs");
  });
});
