import { expect, test } from "./fixtures";

const URL = "/settings/agenttemplates/kagent/coder?clock=frozen";

test.describe("template skills field", () => {
  test("pick several skills with their dependencies in one step, no inline editor @main", async ({ page }, info) => {
    await page.goto(URL);
    const field = page.getByRole("group", { name: /^Skills/ });
    await expect(field).toBeVisible();
    await expect(field.getByRole("button", { name: /^\+?\s*Add skill$/ })).toHaveCount(0);
    await expect(field.getByRole("textbox", { name: /name|source/i })).toHaveCount(0);

    const rows = field.locator(".row");
    const before = await rows.count();
    const trigger = field.getByRole("button", { name: "Add skills" });
    await trigger.click();
    const panel = field.getByRole("group", { name: "Pick skills" });
    await panel.getByRole("checkbox", { name: "review-diff" }).check();
    await panel.getByRole("checkbox", { name: "bump-chart" }).check();
    const preview = panel.locator(".skill-picker__preview");
    await expect(preview).toContainText("also adds check-spec (needed by review-diff)");
    await expect(preview).toContainText("review-diff: any-agents/session_get");

    const confirm = panel.getByRole("button", { name: "Add selected" });
    const t = (await trigger.boundingBox())!;
    const p = (await preview.boundingBox())!;
    const c = (await confirm.boundingBox())!;
    const box = (await field.boundingBox())!;
    expect(p.y).toBeGreaterThanOrEqual(t.y + t.height);
    expect(p.y + p.height).toBeLessThanOrEqual(c.y);
    expect(t.width).toBeLessThan(box.width);
    await page.screenshot({ path: info.outputPath("picker-open.png"), fullPage: true });

    await confirm.click();
    await expect(panel).toHaveCount(0);
    await expect(rows).toHaveCount(before + 3);
    await expect(field.getByRole("button", { name: "Remove skill check-spec" })).toBeDisabled();
    await expect(field.getByText("needed by review-diff")).toBeVisible();
    await expect(field.getByRole("button", { name: "Remove skill bump-chart" })).toBeEnabled();

    const row = (await rows.first().boundingBox())!;
    const t2 = (await field.getByRole("button", { name: "Add skills" }).boundingBox())!;
    expect(Math.abs(t2.x - row.x)).toBeLessThanOrEqual(1);
    expect(await field.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath("field-after.png"), fullPage: true });
  });
});
