import { expect, test } from "./fixtures";
import { bar, frozen, save, snackbar } from "./webhooks.helpers";

test.describe("webhooks", () => {
  test("the list is a lane of tiles, New is a tile, the selected tile stays beside the detail", async ({ page }) => {
    test.skip((page.viewportSize()?.width ?? 0) < 600, "a phone shows the list or the detail");
    await page.goto(frozen("/webhooks"));
    const lane = page.getByRole("navigation", { name: "Webhooks list" });
    await expect(lane.getByRole("button", { name: "New webhook" })).toBeVisible();
    const tile = lane.getByRole("link", { name: "github" });
    await tile.click();
    await expect(page).toHaveURL(/\/webhooks\/github$/);
    await expect(lane).toBeVisible();
    await expect(tile).toHaveAttribute("aria-current", "page");
  });

  test("create: where from, who may, one rule @main", async ({ page }) => {
    await page.goto(frozen("/webhooks"));
    await page.getByRole("button", { name: "New webhook" }).click();
    const dialog = page.getByRole("dialog", { name: "New webhook" });
    await expect(dialog.getByRole("combobox", { name: "Agent" })).not.toHaveText("");
    await dialog.getByRole("button", { name: "Create webhook" }).click();
    await expect(dialog.getByText("Use lower case letters").first()).toBeVisible();
    await dialog.getByRole("textbox", { name: "Name", exact: true }).fill("e2e-hook");
    await dialog.getByRole("textbox", { name: "Secret name" }).fill("e2e-secret");
    await dialog.getByRole("textbox", { name: "Repositories" }).fill("example-owner/app-a");
    await dialog.getByRole("textbox", { name: "Who may send and author" }).fill("example-owner");
    await dialog.getByRole("button", { name: "Create webhook" }).click();
    await expect(page).toHaveURL(/\/webhooks\/e2e-hook$/);
    await expect(page.getByRole("heading", { level: 1, name: "e2e-hook" })).toBeVisible();
    await expect(page.getByTestId("webhook-url")).toContainText("/hooks/e2e-hook");
  });

  test("a form edit keeps the fields the form does not know @main", async ({ page }) => {
    await page.goto(frozen("/webhooks/github"));
    await expect(bar(page)).toHaveCount(0);
    await page.getByRole("textbox", { name: "Key in the Secret" }).fill("OTHER_KEY");
    await expect(bar(page)).toContainText("1 change");
    await save(page).click();
    await expect(snackbar(page)).toContainText("Saved");
    await page.getByRole("tab", { name: "YAML" }).click();
    const yaml = page.locator(".cm-content");
    await expect(yaml).toContainText("OTHER_KEY");
    await expect(yaml).toContainText("futureField");
  });

  test("a webhook kept in git is read only and points at its file", async ({ page }) => {
    await page.goto(frozen("/webhooks/gitlab"));
    const box = page.getByTestId("managed-box");
    await expect(box).toContainText("Read only");
    await expect(box.getByRole("link", { name: "Open the file" })).toHaveJSProperty("href", "https://git.example.com/example-org/deploy/blob/main/agents/webhooks/gitlab.yaml");
    await expect(page.getByRole("tab", { name: "YAML" })).toHaveCount(0);
  });
});
