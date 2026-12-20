import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { mock, tabTo, ticks } from "./mock";

const width = (page: Page) => page.viewportSize()!.width;
const rowOf = (page: Page, title: RegExp) => page.getByRole("treeitem", { name: title });

async function tops(page: Page): Promise<number[]> {
  return page.locator(".agents-rows [data-session-id]").evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
}

test("the list is a tree with groups, and the selected row is marked @main", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  const tree = page.getByRole("tree", { name: "Agents" });
  await expect(tree.getByRole("treeitem", { name: /Needs you \(2\)/ })).toBeVisible();
  await expect(rowOf(page, /Rotate Registry robot token/)).toHaveAttribute("aria-expanded", "false");
  await rowOf(page, /Rotate Registry robot token/).click();
  await expect(page).toHaveURL(/\/agents\/s-registry$/);
  if (width(page) >= 840) await expect(rowOf(page, /Rotate Registry robot token/)).toHaveAttribute("aria-selected", "true");
});

test("every active agent is a tab above the open one, and the selected tab follows the route", async ({ page }) => {
  test.skip(width(page) < 840, "the strip sits in the detail pane");
  await page.goto("/agents/s-registry?clock=frozen");
  const strip = page.locator("m3e-tabs[aria-label='Active agents']");
  const tabs = strip.getByRole("tab");
  await expect(tabs).toHaveCount(7);
  await expect(tabs.filter({ hasText: "Weekly cost report" })).toHaveCount(1);
  await expect(tabs.filter({ hasText: "Morning cost scan" })).toHaveCount(0);
  await tabs.filter({ hasText: "Review !42" }).click();
  await expect(page).toHaveURL(/\/agents\/s-mr42$/);
  await expect(tabs.filter({ hasText: "Review !42" })).toHaveAttribute("aria-selected", "true");
  await page.goto("/agents/s-market?clock=frozen");
  await expect(page.locator("h1").first()).toBeVisible();
  await expect(strip.getByRole("tab", { selected: true })).toHaveCount(0);
});

test("arrow keys walk the tree, right opens a parent, left closes it", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  const parent = rowOf(page, /Rotate Registry robot token/);
  await parent.focus();
  await page.keyboard.press("ArrowRight");
  await expect(parent).toHaveAttribute("aria-expanded", "true");
  await page.keyboard.press("ArrowDown");
  await expect(page.locator("[role=treeitem]:focus")).toHaveAttribute("aria-level", "3");
  await page.keyboard.press("ArrowLeft");
  await expect(parent).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await expect(parent).toHaveAttribute("aria-expanded", "false");
});

test("a collapsed parent shows its most urgent child", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /S-18 task 3/)).toContainText("2 children, 1 working");
});

test("search and state chips narrow the list", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  await page.getByRole("button", { name: "Needs you" }).first().click();
  await expect(page.locator(".agents-rows [data-session-id]")).toHaveCount(2);
  await page.getByRole("button", { name: "Clear filters" }).click();
  await page.getByRole("searchbox").fill("registry");
  await expect(page.locator(".agents-rows [data-session-id]")).toHaveCount(1);
});

test("agent in the address shows only that agent's sessions", async ({ page }) => {
  await page.goto("/agents?clock=frozen&agent=kagent/implementor");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  await expect(rowOf(page, /Review !42/)).toHaveCount(0);
  await expect(rowOf(page, /Library cleanup/)).toHaveCount(0);
  await page.getByRole("radio", { name: "More filters (1)" }).click();
  await expect(page.getByRole("combobox", { name: "Agent" })).toContainText("implementor");
});

test("new rows wait behind N new while the list is in use, and do not move it", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  const before = await tops(page);
  await rowOf(page, /Rotate Registry robot token/).focus();
  await mock(page, (m) => m.sim.spawnFromSchedule());
  const more = page.getByRole("button", { name: "1 new" });
  await expect(more).toBeVisible();
  expect(await tops(page)).toEqual(before);
  await more.click();
  await expect(page.locator(".agents-rows [data-session-id]")).toHaveCount(before.length + 1);
  await expect(page.getByRole("button", { name: "1 new" })).toHaveCount(0);
});

test("an untouched list takes new rows at once", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  const n = await page.locator(".agents-rows [data-session-id]").count();
  await page.mouse.move(2, 2);
  await mock(page, (m) => m.sim.spawnFromSchedule());
  await expect(page.locator(".agents-rows [data-session-id]")).toHaveCount(n + 1);
});

test("start an agent: dialog with agent, first message and project @main", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await page.getByRole("button", { name: "Start an agent" }).first().click();
  const dialog = page.getByRole("dialog", { name: "Start an agent" });
  await expect(dialog).toBeVisible();
  if (width(page) < 600) {
    const box = await dialog.boundingBox();
    expect(box!.width).toBeGreaterThanOrEqual(width(page) - 1);
  }
  // The dialog content is slotted into the component, so its fields are found from the page, not from the dialog.
  await expect(page.getByRole("textbox", { name: /Project/ })).toBeVisible();
  await page.getByRole("textbox", { name: /First message/ }).fill("Check the nightly backup");
  await page.getByRole("button", { name: "Start", exact: true }).click();
  await expect(page).toHaveURL(/\/agents\/s-/);
  await expect(page.getByRole("group", { name: "Notification" })).toContainText("Started");
});

test.describe("session", () => {
  test("approve push: numbers, send back and review @main", async ({ page }) => {
    await page.goto("/agents/s-registry?clock=frozen");
    const block = page.locator("#decision");
    await expect(block).toContainText("6 files");
    await expect(block).toContainText("+34");
    await expect(block).toContainText("-18");
    await expect(block.getByRole("button", { name: "Send back" })).toBeVisible();
    await block.getByRole("button", { name: "Review changes" }).click();
    await expect(page).toHaveURL(/\/agents\/s-registry\/review$/);
  });

  test("tabs: changes and details", async ({ page }) => {
    await page.goto("/agents/s-registry?clock=frozen");
    if (width(page) < 1100) {
      await page.getByRole("tab", { name: /Changes/ }).click();
    }
    await expect(page.getByRole("button", { name: "Review changes" }).last()).toBeVisible();
    await page.getByRole("tab", { name: "Details" }).click();
    await expect(page.getByText("Session id")).toBeVisible();
    await expect(page.getByRole("button", { name: /Copy .*id/i }).first()).toBeVisible();
  });

  test("a question answers with an option and says what is next", async ({ page }) => {
    await page.goto("/agents/s-4k?clock=frozen");
    // One tap only picks; nothing is sent until the button is pressed
    await page.getByRole("radio", { name: "Keep all originals" }).click();
    await expect(page.getByRole("group", { name: "Notification" })).toHaveCount(0);
    await expect(page.locator("#decision")).toHaveCount(1);
    await page.getByRole("button", { name: "Send answer" }).click();
    await expect(page.getByRole("group", { name: "Notification" })).toContainText("Answered");
    await expect(page.locator("#decision")).toHaveCount(0);
  });

  test("the snackbar keeps its text readable and stays above the message field", async ({ page }) => {
    await page.goto("/agents/s-4k?clock=frozen");
    await page.getByRole("radio", { name: "Keep all originals" }).click();
    await page.getByRole("button", { name: "Send answer" }).click();
    const bar = page.getByRole("group", { name: "Notification" });
    await expect(bar).toContainText("Next:");
    const m = await page.evaluate(() => {
      const r = (s: string) => document.querySelector(s)!.getBoundingClientRect();
      const text = document.querySelector(".ui-snackbar__text") as HTMLElement;
      return {
        bar: r(".ui-snackbar"),
        text: r(".ui-snackbar__text"),
        action: r(".ui-snackbar__action"),
        dock: r(".session__bottom"),
        lines: Math.round(text.getBoundingClientRect().height / parseFloat(getComputedStyle(text).lineHeight)),
        pad: parseFloat(getComputedStyle(text).paddingTop) * 2,
      };
    });
    // Not squeezed: at most two lines, whatever the width.
    expect(m.lines - Math.round(m.pad / 20)).toBeLessThanOrEqual(2);
    expect(m.text.width).toBeGreaterThan(Math.min(200, m.bar.width / 2));
    // Above the docked field, never over it.
    expect(m.bar.bottom).toBeLessThanOrEqual(m.dock.top + 0.5);
    // When text and action do not share a line, the action is on the second line.
    if (m.action.top >= m.text.bottom - 1) expect(m.text.width).toBeGreaterThan(m.bar.width - 40);
  });

  test("an open question has one text field, and it answers", async ({ page }) => {
    await page.goto("/agents/s-4k?clock=frozen");
    await expect(page.getByRole("textbox")).toHaveCount(1);
    await expect(page.getByRole("textbox", { name: "Or write your own answer" })).toBeVisible();
    await page.getByRole("textbox", { name: "Or write your own answer" }).fill("Keep only the 4K ones");
    await page.getByRole("button", { name: "Answer", exact: true }).click();
    await expect(page.getByRole("group", { name: "Notification" })).toContainText("Answered");
    await expect(page.locator("#decision")).toHaveCount(0);
    await expect(page.getByRole("textbox", { name: /^Message / })).toBeVisible();
  });

  test("tool calls fold into one summary line and open to show input and output", async ({ page }) => {
    await page.goto("/agents/s-registry?clock=frozen");
    const run = page.getByRole("button", { name: /Ran 2 commands/ }).first();
    await run.click();
    const call = page.locator(".call__head").first();
    await call.click();
    await expect(page.locator(".code-block").first()).toBeVisible();
    await expect(page.getByRole("button", { name: /Copy/ }).first()).toBeVisible();
  });

  test("stop asks once and names the running children", async ({ page }) => {
    await page.goto("/agents/s-history?clock=frozen");
    await page.getByRole("button", { name: "Stop" }).click();
    await expect(page.getByRole("alertdialog", { name: "Stop this agent?" })).toBeVisible();
    await expect(page.getByText(/1 child is still running/)).toBeVisible();
    await page.getByRole("button", { name: "Stop", exact: true }).last().click();
    await expect(page.getByRole("group", { name: "Notification" })).toContainText("Stopped");
  });

  test("compact hides the navigation bar on a session", async ({ page }) => {
    test.skip(width(page) >= 600, "compact only");
    await page.goto("/agents/s-registry?clock=frozen");
    await expect(page.getByRole("navigation", { name: "Main" })).toBeHidden();
  });

  test("the message field says what happens to a message while the agent works", async ({ page }) => {
    await page.goto("/agents/s-history?clock=frozen");
    await expect(page.getByText("It starts when the current work is done.").first()).toBeVisible();
  });

  test("the message field grows to six lines, then scrolls", async ({ page }) => {
    await page.goto("/agents/s-history?clock=frozen");
    const field = page.getByRole("textbox", { name: /Message/ });
    await field.fill(Array.from({ length: 12 }, (_, i) => `line ${i}`).join("\n"));
    const h = await field.evaluate((el) => (el as HTMLTextAreaElement).getBoundingClientRect().height);
    expect(h).toBeLessThan(12 * 24 + 40);
    expect(h).toBeGreaterThan(80);
  });

  test("Enter sends on a wide window, and a message is delivered", async ({ page, browserName }) => {
    test.skip(width(page) < 840 || browserName === "webkit", "wide windows only");
    await page.goto("/agents/s-history?clock=frozen");
    const field = page.getByRole("textbox", { name: /Message/ });
    await field.fill("Please also run the linter");
    await field.press("Enter");
    await expect(field).toHaveValue("");
    await expect(page.getByTestId("transcript")).toContainText("Please also run the linter");
  });
});

test("a transcript of 2000 items is virtual, scrolls, and follows", async ({ page }) => {
  await page.goto("/agents/s-history?scenario=long&clock=frozen");
  const log = page.getByTestId("transcript");
  await expect(log).toBeVisible();
  await expect.poll(() => page.locator(".transcript__item").count()).toBeGreaterThan(0);
  expect(await page.locator(".transcript__item").count()).toBeLessThan(200);
  // At the end: following.
  await expect.poll(() => log.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThan(40);
  // Scroll away: following stops and the jump button names what is new.
  await log.evaluate((el) => (el.scrollTop = 0));
  await expect(page.getByRole("button", { name: /Jump to latest/ })).toBeVisible();
  await ticks(page, 3);
  await expect(page.getByRole("button", { name: /Jump to latest, \d+ new/ })).toBeVisible();
  await page.getByRole("button", { name: /Jump to latest/ }).click();
  await expect.poll(() => log.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThan(40);
  // Following again: new items keep the view at the end.
  await ticks(page, 5);
  await expect.poll(() => log.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThan(40);
  await expect(page.getByRole("button", { name: /Jump to latest/ })).toHaveCount(0);
});

test("a lost connection keeps typed text and turns server actions off with a reason @main", async ({ page }) => {
  await page.goto("/agents/s-history?clock=frozen");
  const field = page.getByRole("textbox", { name: /Message/ });
  await field.fill("Keep this text");
  await mock(page, (m) => m.setOffline(true));
  const banner = page.getByTestId("connection-banner").first();
  await expect(banner).toContainText("Showing");
  await expect(banner.getByRole("button", { name: "Try now" })).toBeVisible();
  await expect(field).toHaveValue("Keep this text");
  await expect(page.getByRole("button", { name: "Send message" })).toBeDisabled();
  await expect(page.getByText("No connection to the server.").first()).toBeAttached();
  // Back: the text is still there and sending works again.
  await mock(page, (m) => m.setOffline(false));
  await banner.getByRole("button", { name: "Try now" }).click();
  await expect(page.getByTestId("connection-banner")).toHaveCount(0);
  await expect(field).toHaveValue("Keep this text");
  await expect(page.getByRole("button", { name: "Send message" })).toBeEnabled();
});

test("a session deleted while open stays readable, says so, and keeps the typed text @main", async ({ page }) => {
  await page.goto("/agents/s-history?clock=frozen");
  const field = page.getByRole("textbox", { name: /Message/ });
  await field.fill("Keep this too");
  await mock(page, (m) => void m.api.deleteSession("s-history"));
  await expect(page.getByTestId("session-state")).toContainText("no longer exists");
  await expect(page.getByTestId("transcript")).toBeVisible();
  await expect(field).toHaveValue("Keep this too");
  await expect(page.getByRole("button", { name: "Send message" })).toBeDisabled();
  await expect(page.getByRole("button", { name: "All agents" })).toBeVisible();
});

test("typed text survives a reload, per session", async ({ page }) => {
  await page.goto("/agents/s-history?clock=frozen");
  await page.getByRole("textbox", { name: /Message/ }).fill("Draft for history");
  await page.reload();
  await expect(page.getByRole("textbox", { name: /Message/ })).toHaveValue("Draft for history");
  await page.goto("/agents/s-registry?clock=frozen");
  await expect(page.getByRole("textbox", { name: /Message/ })).toHaveValue("");
});

test("keyboard only: find a working agent, read what it does, send a message, stop it", async ({ page, browserName }) => {
  test.skip(browserName === "webkit", "Safari does not tab to controls without a system setting");
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  await tabTo(page, /^Needs you \(2\)/);
  for (let i = 0; i < 30; i++) {
    const text = await page.evaluate(() => document.activeElement?.textContent ?? "");
    if (/history-service paging/.test(text)) break;
    await page.keyboard.press("ArrowDown");
  }
  await expect(page.locator("[role=treeitem]:focus")).toContainText("history-service paging");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/agents\/s-history$/);
  await expect(page.getByTestId("session-state")).toContainText("Now:");
  await tabTo(page, /Message/);
  await page.keyboard.type("Run the tests once more");
  await tabTo(page, /Send message/);
  await page.keyboard.press("Enter");
  await expect(page.getByTestId("transcript")).toContainText("Run the tests once more");
  await page.locator("body").focus();
  await tabTo(page, /^Stop/);
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop this agent?" })).toBeVisible();
  await tabTo(page, /^Stop$/);
  await page.keyboard.press("Enter");
  await expect(page.getByRole("group", { name: "Notification" })).toContainText("Stopped");
});

for (const scheme of ["light", "dark"] as const) {
  test.describe(`axe ${scheme}`, () => {
    test.use({ colorScheme: scheme });
    for (const [name, url] of [
      ["list", "/agents?clock=frozen"],
      ["list empty", "/agents?clock=frozen&scenario=empty"],
      ["list errors", "/agents?clock=frozen&scenario=errors"],
      ["session push", "/agents/s-registry?clock=frozen"],
      ["session question", "/agents/s-4k?clock=frozen"],
      ["session failed", "/agents/s-jf?clock=frozen#error"],
      ["session long", "/agents/s-history?scenario=long&clock=frozen"],
    ] as const) {
      test(`agents ${name}`, async ({ page }) => {
        await page.goto(url);
        await expect(page.locator("h1").first()).toBeVisible();
        await page.waitForTimeout(500);
        const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
        expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`)).toEqual([]);
      });
    }
    test("agents session details and changes", async ({ page }) => {
      await page.goto("/agents/s-registry?clock=frozen");
      await page.getByRole("tab", { name: "Details" }).click();
      await page.waitForTimeout(300);
      let r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
      expect(r.violations.map((v) => v.id)).toEqual([]);
      if (width(page) < 1100) {
        await page.getByRole("tab", { name: /Changes/ }).click();
        await page.waitForTimeout(300);
        r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
        expect(r.violations.map((v) => v.id)).toEqual([]);
      }
    });
  });
}

test("the 320 px window has no horizontal scroll on the list or a session", async ({ page }) => {
  test.skip(width(page) > 400, "phones only");
  await page.setViewportSize({ width: 320, height: 700 });
  for (const url of ["/agents?clock=frozen", "/agents/s-registry?clock=frozen", "/agents/s-history?scenario=long&clock=frozen"]) {
    await page.goto(url);
    await expect(page.locator("h1").first()).toBeVisible();
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow, url).toBeLessThanOrEqual(0);
  }
});
