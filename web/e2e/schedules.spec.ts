import { expect, test } from "./fixtures";
import { frozen } from "./webhooks.helpers";

test.describe("schedules", () => {
  test("create: a time, an agent and a prompt @main", async ({ page }) => {
    await page.goto(frozen("/schedules"));
    await page.getByRole("button", { name: "New schedule" }).click();
    const dialog = page.getByRole("dialog", { name: "New schedule" });
    await expect(dialog.getByRole("combobox", { name: "Agent" })).not.toHaveText("");
    await dialog.getByRole("textbox", { name: "Name" }).fill("e2e-schedule");
    await dialog.getByRole("textbox", { name: "Prompt", exact: true }).fill("Look at the open pull requests.");
    await dialog.getByRole("button", { name: "Create schedule" }).click();
    await expect(page).toHaveURL(/\/schedules\/e2e-schedule$/);
    await expect(page.getByRole("heading", { level: 1, name: "e2e-schedule" })).toBeVisible();
    await expect(page.getByTestId("schedule-next-runs").getByRole("listitem")).toHaveCount(3);
  });
});
