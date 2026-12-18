import type { Page } from "@playwright/test";
import { expect, test } from "./review.fixtures";
import type { MockHandle } from "./review.fixtures";

const announce = (page: Page, ids: string[]) =>
  page.evaluate((list) => list.forEach((id) => (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.sim.announceForge(id)), ids);

test.describe("calls to open or merge a pull request", () => {
  // Playwright requires the destructuring pattern for the fixtures argument, even when no fixture is used.
  // eslint-disable-next-line no-empty-pattern
  test.beforeEach(({}, testInfo) => {
    test.skip(!["desktop-1440", "phone-390", "webkit-390"].includes(testInfo.project.name), "flows run at 390 and 1440");
  });

  test("a merge is approved with the head on screen and its own tick, and says the agent can do it once @main", async ({ page }) => {
    await page.goto("/?clock=frozen");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await announce(page, ["fa-merge", "fa-open"]);
    await page.getByRole("link", { name: /Approve a merge/ }).click();
    await expect(page).toHaveURL(/\/approvals\/fa-merge$/);
    await expect(page.getByRole("heading", { name: "infra-coder wants to merge #12 in example-org/deploy" })).toBeVisible();
    await expect(page.getByLabel("Options of the call")).toContainText("squash");
    await page.evaluate(() => {
      const m = (window as unknown as { __anyAgentsMock: { api: { decideForge(i: string, d: unknown): Promise<unknown> } } }).__anyAgentsMock;
      const w = window as unknown as { __sent?: unknown[] };
      w.__sent = [];
      const real = m.api.decideForge.bind(m.api);
      m.api.decideForge = (i, d) => {
        w.__sent!.push(d);
        return real(i, d);
      };
    });
    const approve = page.getByRole("button", { name: "Approve merge" });
    await expect(approve).toBeDisabled();
    const tick = page.getByRole("checkbox", { name: "I know 1 part is hidden" });
    await tick.check();
    await expect(approve).toBeEnabled();

    // The tick belongs to this call: the next one asks again.
    await page.goBack();
    await page.getByRole("link", { name: /Approve a pull request/ }).click();
    await expect(page.getByRole("checkbox", { name: "I know 1 part is hidden" })).not.toBeChecked();
    await expect(page.getByRole("button", { name: "Approve opening" })).toBeDisabled();
    await page.goBack();

    await page.getByRole("link", { name: /Approve a merge/ }).click();
    await page.getByRole("checkbox", { name: "I know 1 part is hidden" }).check();
    await page.getByRole("button", { name: "Approve merge" }).click();
    const unviewed = page.locator("m3e-dialog[open]");
    await unviewed.waitFor({ timeout: 2000 }).then(() => unviewed.getByRole("button", { name: "Approve merge" }).click(), () => undefined);
    await expect(page.getByText(/Approved by you\. The agent can do it once, until/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve merge" })).toHaveCount(0);
    const sent = await page.evaluate(() => (window as unknown as { __sent: unknown[] }).__sent);
    expect(sent).toEqual([{ approve: true, expectedHead: "8".repeat(40), acknowledgeHidden: true }]);
  });

  test("a merge whose head is not known cannot be approved, and the note says why @main", async ({ page }) => {
    await page.goto("/approvals/fa-merge-unknown?clock=frozen");
    await expect(page.getByRole("heading", { name: /wants to merge #7/ })).toBeVisible();
    await expect(page.getByText("The head commit of this pull request is not known, so it cannot be approved.")).toBeVisible();
    await expect(page.getByText("The changes cannot be shown")).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve merge" })).toBeDisabled();
    await expect(page.getByRole("button", { name: "Reject" })).toBeEnabled();
  });
});
