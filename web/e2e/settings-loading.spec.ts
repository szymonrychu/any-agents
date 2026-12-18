import type { Page, Route } from "@playwright/test";
import { expect, test } from "@playwright/test";

const json = (body: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
const kinds = { items: [{ id: "agenttemplates", kind: "AgentTemplate", group: "example.test", version: "v1", title: "Agent templates", section: "Agents", namespaced: true, writable: true }], next_cursor: "" };
const item = { kind: "AgentTemplate", name: "helper", namespace: "agents", version: "1", object: {}, yaml: "", conditions: [], used_by: [], managed_by: { source: "cluster", writable: true }, summary: "A helper" };

async function open(page: Page, list: (route: Route) => Promise<void>) {
  await page.route("**/api/v1/resource-kinds", (r) => r.fulfill(json(kinds)));
  await page.route("**/api/v1/resources/agenttemplates**", list);
  await page.goto("/settings/agenttemplates?http=1");
}

test("a slow list shows loading and then the items, never the empty text", async ({ page }) => {
  await open(page, async (route) => {
    await new Promise((r) => setTimeout(r, 6000));
    await route.fulfill(json({ items: [item], next_cursor: "" }));
  });
  await expect(page.getByRole("status", { name: /is loading/ })).toBeVisible();
  await expect(page.getByText("No agent templates yet")).toHaveCount(0);
  await expect(page.getByText("This takes longer than usual.")).toBeVisible({ timeout: 5000 });
  await expect(page.getByText("No agent templates yet")).toHaveCount(0);
  await expect(page.getByText("helper")).toBeVisible({ timeout: 8000 });
});

test("a dropped request shows the error with Try again, never the empty text", async ({ page }) => {
  let n = 0;
  await open(page, async (route) => {
    n++;
    if (n <= 3) return route.abort();
    return route.fulfill(json({ items: [item], next_cursor: "" }));
  });
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible({ timeout: 15000 });
  await expect(page.getByText("No agent templates yet")).toHaveCount(0);
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByText("helper")).toBeVisible();
});
