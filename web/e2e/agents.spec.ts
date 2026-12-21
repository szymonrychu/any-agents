import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { mock, tabTo, ticks } from "./mock";

const width = (page: Page) => page.viewportSize()!.width;
const lane = (page: Page) => page.getByRole("navigation", { name: "Agents list" });
const rowOf = (page: Page, title: RegExp) => lane(page).getByRole("link", { name: title });
const rows = (page: Page) => lane(page).getByRole("link");
const filterTile = (page: Page) => lane(page).getByRole("button", { name: /^Filter/ });

async function tops(page: Page): Promise<number[]> {
  return rows(page).evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
}

test("the list is a lane of tiles with full titles in group order, and the selected tile is marked @main", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  const long = rowOf(page, /S-18 task 3/);
  await expect(long).toContainText("S-18 task 3: history-service paging with an opaque cursor");
  const names = await rows(page).allInnerTexts();
  const at = (t: string) => names.findIndex((n) => n.includes(t));
  expect(at("Rotate Registry")).toBeGreaterThanOrEqual(0);
  expect(Math.max(at("Rotate Registry"), at("Library cleanup"))).toBeLessThan(Math.min(at("S-18 task 3"), at("Review !42")));
  expect(Math.max(at("S-18 task 3"), at("Review !42"))).toBeLessThan(at("Renovate"));
  await rowOf(page, /Rotate Registry robot token/).click();
  await expect(page).toHaveURL(/\/agents\/s-registry$/);
  if (width(page) >= 600) await expect(rowOf(page, /Rotate Registry robot token/)).toHaveAttribute("aria-current", "page");
});

test("every active agent is a tab above the open one, and the selected tab follows the route", async ({ page }) => {
  test.skip(width(page) < 840, "the strip sits in the detail pane");
  await page.goto("/agents/s-registry?clock=frozen");
  const strip = page.locator("m3e-tabs[aria-label='Active agents']");
  const tabs = strip.getByRole("tab");
  await expect(tabs).toHaveCount(7);
  await expect(tabs.filter({ hasText: "Weekly cost report" })).toHaveCount(0);
  await expect(tabs.filter({ hasText: "Weekly cluster drift report" })).toHaveCount(1);
  await expect(tabs.filter({ hasText: "Morning cost scan" })).toHaveCount(0);
  await tabs.filter({ hasText: "Review !42" }).click();
  await expect(page).toHaveURL(/\/agents\/s-mr42$/);
  await expect(tabs.filter({ hasText: "Review !42" })).toHaveAttribute("aria-selected", "true");
  await page.goto("/agents/s-market?clock=frozen");
  await expect(page.locator("h1").first()).toBeVisible();
  await expect(strip.getByRole("tab", { selected: true })).toHaveCount(0);
});

test("a queued message shows in its session, never as its own tab or tile @main", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Weekly cluster drift report/)).toBeVisible();
  await expect(lane(page).getByText(/Message to/)).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /Message to/ })).toHaveCount(0);
  await page.goto("/agents/s-drift?clock=frozen");
  await expect(page.getByTestId("session-state")).toHaveText('Number 1 in the queue: No free slot in pool "default"');
  if (width(page) >= 840) {
    const tab = page.locator("m3e-tabs[aria-label='Active agents']").getByRole("tab", { name: /Weekly cluster drift report/ });
    await expect(tab).toHaveAttribute("aria-selected", "true");
  }
});

test("a waiting message ends the Activity of its session with the queued note", async ({ page }) => {
  await page.goto("/agents/s-drift?clock=frozen");
  const last = page.locator("#panel-activity .trow").last();
  await expect(last).toContainText("Also list the CRDs that drifted.");
  await expect(last).toContainText("Waits in the queue as its own run");
});

test("a done agent idle under an hour has no tab unless open", async ({ page }) => {
  test.skip(width(page) < 840, "the strip sits in the detail pane");
  const strip = page.locator("m3e-tabs[aria-label='Active agents']");
  await page.goto("/agents/s-mr42?clock=frozen");
  await expect(strip.getByRole("tab", { name: /Review !42/ })).toBeVisible();
  await expect(strip.getByRole("tab", { name: /Weekly cost report/ })).toHaveCount(0);
  await page.goto("/agents/s-reporter?clock=frozen");
  await expect(page.locator("h1").first()).toBeVisible();
  await expect(strip.getByRole("tab", { name: /Weekly cost report/ })).toHaveCount(0);
});

test("/agents lands on the tabs view of the active agents", async ({ page }) => {
  test.skip(width(page) < 840, "the strip sits in the detail pane");
  await page.goto("/agents?clock=frozen");
  await expect(page).toHaveURL(/\/agents\/s-/);
  const tabs = page.locator("m3e-tabs[aria-label='Active agents']").getByRole("tab");
  await expect(tabs).toHaveCount(7);
  await expect(tabs.and(page.locator("[aria-selected=true]"))).toHaveCount(1);
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
});

test("/agents with no active agent says to pick one", async ({ page }) => {
  test.skip(width(page) < 600, "a phone shows the list alone");
  await page.goto("/agents?clock=frozen&scenario=empty");
  await expect(page.getByText("Pick an agent to follow it.")).toBeVisible();
  await expect(page).toHaveURL(/\/agents(\?|$)/);
});

test("sub-agents show as tiles right after their root", async ({ page }) => {
  test.skip(width(page) < 600, "the lane folds away on a phone once an agent is open");
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Check chart consumers/)).toBeVisible();
  const names = await rows(page).allInnerTexts();
  const root = names.findIndex((n) => n.includes("Rotate Registry"));
  expect(names[root + 1]).toContain("Check chart consumers of the Registry robot secret");
});

test("the Filter tile menu narrows the list and counts the filters", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  await filterTile(page).click();
  await page.getByRole("menuitem", { name: /Needs you/ }).click();
  await expect(rows(page)).toHaveCount(2);
  await expect(filterTile(page)).toContainText("1");
  await filterTile(page).click();
  await page.getByRole("menuitem", { name: /Agent and started by/ }).click();
  await page.getByRole("combobox", { name: "Agent" }).click();
  await page.getByRole("option", { name: "chat-agent" }).click();
  await expect(rows(page)).toHaveCount(1);
  await expect(filterTile(page)).toContainText("2");
});

test("the Sort tile menu reorders the list", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  await lane(page).getByRole("button", { name: /^Sort/ }).click();
  await page.getByRole("menuitem", { name: "Name A-Z" }).click();
  await expect(rows(page).first()).toContainText("Bump the gallery chart");
  await expect(rows(page).nth(1)).toContainText("Docs pass");
});

test("agent in the address shows only that agent's sessions", async ({ page }) => {
  await page.goto("/agents?clock=frozen&agent=kagent/implementor");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  await expect(rowOf(page, /Review !42/)).toHaveCount(0);
  await expect(rowOf(page, /Library cleanup/)).toHaveCount(0);
  await expect(filterTile(page)).toContainText("1");
  await filterTile(page).click();
  await page.getByRole("menuitem", { name: /Agent and started by/ }).click();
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
  await expect(rows(page)).toHaveCount(before.length + 1);
  await expect(page.getByRole("button", { name: "1 new" })).toHaveCount(0);
});

test("an untouched list takes new rows at once", async ({ page }) => {
  await page.goto("/agents?clock=frozen");
  await expect(rowOf(page, /Rotate Registry robot token/)).toBeVisible();
  const n = await rows(page).count();
  await page.mouse.move(2, 2);
  await mock(page, (m) => m.sim.spawnFromSchedule());
  await expect(rows(page)).toHaveCount(n + 1);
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

  test("the session has Activity and Spec tabs only when it works on a spec", async ({ page }) => {
    await page.goto("/agents/s-history?clock=frozen");
    const tabs = page.locator('[aria-label="Parts of this agent"]');
    await expect(tabs.getByRole("tab")).toHaveText(["Activity", "Spec"]);
    await tabs.getByRole("tab", { name: "Spec" }).click();
    await expect(page.getByText("queue-limits", { exact: true })).toBeVisible();
    await expect(page.getByRole("link", { name: "Open the spec" })).toHaveAttribute("href", "/specifications/queue-limits");
    await page.goto("/agents/s-4k?clock=frozen");
    await expect(page.locator('[aria-label="Parts of this agent"]')).toHaveCount(0);
    await expect(page.getByRole("tab", { name: /Details|Changes/ })).toHaveCount(0);
  });

  test("the More menu renames, archives and deletes", async ({ page }) => {
    await page.goto("/agents/s-4k?clock=frozen");
    await page.getByRole("button", { name: "More" }).click();
    for (const name of ["Rename", "Archive", "Delete"]) await expect(page.getByRole("menuitem", { name })).toBeVisible();
    await page.getByRole("menuitem", { name: "Rename" }).click();
    await expect(page.getByRole("dialog", { name: "Rename" })).toBeVisible();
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

  test("from 1100 px the side shows every tool call in order", async ({ page }) => {
    test.skip(width(page) < 1100, "the side stands beside the Activity from 1100 px");
    await page.goto("/agents/s-registry?clock=frozen");
    const side = page.getByRole("complementary", { name: "Tool calls" });
    await expect(side).toBeVisible();
    const sideBox = (await side.boundingBox())!;
    const activityBox = (await page.locator("#panel-activity").boundingBox())!;
    expect(sideBox.x).toBeGreaterThanOrEqual(activityBox.x + activityBox.width - 1);
    const calls = await page.evaluate(async () => {
      const api = (window as unknown as { __anyAgentsMock: { api: { getTranscript(id: string, o: { limit: number }): Promise<{ items: { kind: string; name: string; input: Record<string, unknown> }[] }> } } }).__anyAgentsMock.api;
      return (await api.getTranscript("s-registry", { limit: 200 })).items.filter((i) => i.kind === "tool_call");
    });
    const expected = calls.map((c) => {
      if (c.name === "Bash") return String(c.input.description);
      const m = /^mcp__(.+?)__(.+)$/.exec(c.name);
      return m ? `${m[1]}: ${m[2]!.replaceAll("_", " ")}` : `${c.name} ${String(c.input.file_path)}`;
    });
    const older = side.getByRole("button", { name: "Show older" });
    while (await older.isVisible()) await older.click({ timeout: 1000 }).catch(() => undefined);
    await expect(side.locator(".call__label")).toHaveCount(expected.length);
    expect(await side.locator(".call__label").allInnerTexts()).toEqual(expected);
    await side.locator(".call__head").first().click();
    await expect(side.locator(".code-block").first()).toBeVisible();
  });

  test("a phone has no tool call side", async ({ page }) => {
    test.skip(width(page) > 400, "phones only");
    await page.goto("/agents/s-registry?clock=frozen");
    await expect(page.locator("#panel-activity")).toBeVisible();
    await expect(page.locator('aside[aria-label="Tool calls"]')).toHaveCount(0);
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
  const target = rowOf(page, /history-service paging/);
  for (let i = 0; i < 40 && !(await target.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press("Tab");
  await expect(target).toBeFocused();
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
    test("agents session spec and menu", async ({ page }) => {
      await page.goto("/agents/s-history?clock=frozen");
      await page.getByRole("tab", { name: "Spec" }).click();
      await page.waitForTimeout(300);
      let r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
      expect(r.violations.map((v) => v.id)).toEqual([]);
      await page.getByRole("button", { name: "More" }).click();
      await page.waitForTimeout(300);
      r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
      expect(r.violations.map((v) => v.id)).toEqual([]);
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

test("the trigger line links what started the agent", async ({ page }) => {
  await page.goto("/agents/s-history-tests?clock=frozen");
  const line = page.locator(".session__trigger");
  await expect(line).toContainText("Started by");
  await line.getByRole("link", { name: /S-18 task 3/ }).click();
  await expect(page).toHaveURL(/\/agents\/s-history(\?|$)/);
  await page.goto("/agents/s-history-tests?clock=frozen");
  await page.locator(".session__trigger").getByRole("link", { name: "spawn-s-history-1" }).click();
  await expect(page).toHaveURL(/\/messages\/spawn-s-history-1/);
  await page.goto("/agents/s-mr42?clock=frozen");
  await page.locator(".session__trigger").getByRole("link", { name: "github" }).click();
  await expect(page).toHaveURL(/\/webhooks\/github/);
});
