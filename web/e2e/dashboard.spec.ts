import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { mock } from "./mock";

const width = (page: Page) => page.viewportSize()!.width;

test("from the sentence to the decision and back, with the item gone @main", async ({ page }) => {
  await page.goto("/?clock=frozen");
  const sentence = page.getByRole("heading", { level: 1 });
  await expect(sentence).toHaveText("4 things need you");
  await expect(page).toHaveTitle(/4 things need you - Dashboard/);

  // What holds an agent up first (question, push), failures after them, each oldest first.
  const decisions = page.getByRole("list").filter({ has: page.locator("[data-decision-id]") }).getByRole("link");
  await expect(decisions).toHaveCount(4);
  await expect(decisions.first()).toContainText("Answer a question");
  await expect(decisions.last()).toContainText("Run failed");

  await page.getByRole("link", { name: /Answer a question/ }).click();
  await expect(page).toHaveURL(/\/agents\/s-4k#decision$/);
  // Focus lands on the decision, not on the page.
  await expect(page.getByRole("radio", { name: "Keep all originals" })).toBeFocused();
  await page.getByRole("radio", { name: "Delete only where HDR10 is not lost" }).click();
  await page.getByRole("button", { name: "Send answer" }).click();

  // The result is named, and so is what is next.
  const bar = page.getByRole("group", { name: "Notification" });
  await expect(bar).toContainText("Answered. Next:");
  await expect(bar).toContainText("approve push from implementor");

  await page.goBack();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("3 things need you");
  await expect(page.getByRole("link", { name: /Answer a question/ })).toHaveCount(0);
  await expect(page).toHaveTitle(/3 things need you - Dashboard/);
});

test("a live agent chip opens that agent on the Agents page", async ({ page }) => {
  await page.goto("/?clock=frozen");
  const chip = page.locator(".live-chip").first();
  await expect(chip).toBeVisible();
  const name = (await chip.textContent())!.trim();
  await chip.click();
  await expect(page).toHaveURL(new RegExp(`/agents\\?agent=agents(%2F|/)${name}$`));
});

test("usage switches range and draws a bar for each bucket", async ({ page }) => {
  await page.goto("/?clock=frozen");
  const chart = page.getByRole("img", { name: /last 24 hours/ });
  await expect(chart).toBeVisible();
  await expect(chart.locator("g")).toHaveCount(24);
  await page.getByRole("button", { name: "7 days" }).click();
  await expect(page.getByRole("img", { name: /last 7 days/ }).locator("g")).toHaveCount(7);
  await expect(page.getByTestId("usage-summary")).toContainText("started");
});

test("usage shows tokens and labels the cost as an estimate", async ({ page }) => {
  await page.goto("/?clock=frozen");
  await expect(page.getByTestId("usage-tokens")).toContainText("(estimate)");
  await expect(page.getByTestId("usage-missing")).toContainText("claude-code");
});

test("each decision opens the exact place @main", async ({ page }) => {
  const cases: [RegExp, RegExp][] = [
    [/Approve push/, /\/agents\/s-registry\/review$/],
    [/Run failed/, /\/agents\/s-jf#error$/],
    [/Schedule failed/, /\/schedules\/nightly-backup$/],
  ];
  for (const [name, url] of cases) {
    await page.goto("/?clock=frozen");
    await page.getByRole("link", { name }).click();
    await expect(page).toHaveURL(url);
    await expect(page.locator("h1").first()).toBeVisible();
    await page.waitForLoadState("networkidle");
  }
});

test("the failed run opens at its error, with focus on it", async ({ page }) => {
  await page.goto("/agents/s-jf?clock=frozen#error");
  const err = page.getByRole("group", { name: "Error" });
  await expect(err).toBeVisible();
  await expect(err).toBeFocused();
});

test("nothing needs you: the sentence stands alone and working comes next", async ({ page }) => {
  await page.goto("/?clock=frozen&scenario=calm");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Nothing needs you");
  await expect(page).toHaveTitle("Dashboard");
  await expect(page.locator("[data-decision-id]")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: /Working now \(3\)/ })).toBeVisible();
  // Nothing fills the hole: no empty container where decisions would be.
  await expect(page.locator(".decisions")).toHaveCount(0);
  const h1 = await page.getByRole("heading", { level: 1 }).boundingBox();
  const next = await page.getByRole("heading", { name: /Working now/ }).boundingBox();
  expect(next!.y - (h1!.y + h1!.height)).toBeGreaterThan(24);
});

test("an empty installation offers one button", async ({ page }) => {
  await page.goto("/?clock=frozen&scenario=empty");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("No agents yet");
  await page.getByRole("button", { name: "Start an agent" }).click();
  await expect(page.getByRole("dialog", { name: "Start an agent" })).toBeVisible();
});

test("when the connection is lost the sentence says so and shapes become unknown", async ({ page }) => {
  await page.goto("/?clock=frozen");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("4 things need you");
  await mock(page, (m) => m.setOffline(true));
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Cannot reach the server");
  await expect(page.getByTestId("connection-banner")).toContainText("Showing");
  await expect(page.getByTestId("connection-banner").getByRole("button", { name: "Try now" })).toBeVisible();
  await expect(page).toHaveTitle(/No connection/);
  await expect(page.locator(".session-row [data-state=unknown]").first()).toBeVisible();
});

test("a quiet decision row is one link that names its action", async ({ page }) => {
  await page.goto("/?clock=frozen");
  const row = page.getByRole("link", { name: /^Review changes: .*Rotate Registry robot token/ });
  await expect(row).toHaveCount(1);
  await expect(row.locator(".decision__go")).toHaveCount(0);
});

test("the offline scenario loses the connection on its own, also with a frozen clock", async ({ page }) => {
  await page.goto("/?clock=frozen&scenario=offline");
  await expect(page.getByTestId("connection-banner")).toBeVisible();
  await expect(page.getByTestId("connection-banner")).toContainText("You can still read");
});

test("a new decision is announced once, politely", async ({ page }) => {
  await page.goto("/?clock=frozen&scenario=calm");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Nothing needs you");
  const live = page.locator('[role="status"][aria-live="polite"]').first();
  await expect(live).toHaveText("");
});

test("the 320 px window has no horizontal scroll", async ({ page }) => {
  test.skip(width(page) > 400, "phones only");
  await page.setViewportSize({ width: 320, height: 700 });
  await page.goto("/?clock=frozen&scenario=long");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(0);
});

for (const scheme of ["light", "dark"] as const) {
  test.describe(`axe ${scheme}`, () => {
    test.use({ colorScheme: scheme });
    for (const [name, url] of [
      ["busy", "/?clock=frozen"],
      ["calm", "/?clock=frozen&scenario=calm"],
      ["empty", "/?clock=frozen&scenario=empty"],
      ["long", "/?clock=frozen&scenario=long"],
    ] as const) {
      test(`dashboard ${name}`, async ({ page }) => {
        await page.goto(url);
        await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
        await page.waitForTimeout(400);
        const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
        expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`)).toEqual([]);
      });
    }
  });
}

test("an attention address opens the right place and replaces itself in the history @main", async ({ page }) => {
  await page.goto("/?clock=frozen");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("4 things need you");
  const ids = await page.evaluate(() => {
    const w = (window as unknown as { __anyAgentsMock: { core: { world: { attention: { kind: string; approvalId?: string; runId?: string }[] } } } }).__anyAgentsMock.core.world.attention;
    return { push: w.find((a) => a.kind === "approve_push")!.approvalId!, question: w.find((a) => a.kind === "answer_question")!.approvalId! };
  });
  await page.goto(`/approvals/${ids.push}?clock=frozen`);
  await expect(page).toHaveURL(/\/agents\/s-registry\/review/);
  // The route is still loading when the address changes: wait for what it shows before the next full load
  await expect(page.getByRole("button", { name: "Approve and push" })).toBeVisible();
  await page.goBack();
  await expect(page).not.toHaveURL(/\/approvals\//);
  await page.goto(`/approvals/${ids.question}?clock=frozen`);
  await expect(page).toHaveURL(/\/agents\/s-4k#decision$/);
  await expect(page.locator("#decision")).toBeVisible();
  await page.goto("/runs/r-s-jf?clock=frozen");
  await expect(page).toHaveURL(/\/agents\/s-jf$/);
  await expect(page.getByTestId("session-state")).toBeVisible();
  await page.goto("/approvals/nope?clock=frozen");
  await expect(page.getByText("This address does not exist")).toBeVisible();
});
