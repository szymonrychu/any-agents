import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { alert, backToList, bar, compact, discard, frozen, outside, save, snackbar, status, tabTo, twoPanes } from "./webhooks.helpers";

const rowNames = (page: Page) =>
  page.getByTestId("trigger-row").evaluateAll((els) => els.map((e) => [...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join("").trim()));

const cron = (page: Page) => page.getByRole("textbox", { name: "Cron" });
// An input with a list of suggestions is a combobox.
const zone = (page: Page) => page.getByRole("combobox", { name: "Time zone" });
const nextRuns = (page: Page) => page.getByTestId("next-runs").getByRole("listitem");
const day = (page: Page, name: string) => page.getByRole("group", { name: "Days of the week" }).getByRole("button", { name });
const repeats = (page: Page) => page.getByRole("combobox", { name: "Repeats" });

async function choose(page: Page, select: ReturnType<typeof repeats>, option: string) {
  await select.click();
  await page.getByRole("option", { name: option }).click();
}

test.describe("schedules list", () => {
  test("rows say name, on or off, agent, last run and next run; failed first, then by name", async ({ page }) => {
    await page.goto(frozen("/schedules"));
    await expect(page.getByRole("heading", { level: 1, name: "Schedules" })).toBeVisible();
    const rows = page.getByTestId("trigger-row");
    await expect(rows).toHaveCount(4);
    expect(await rowNames(page)).toEqual(["nightly backup check", "morning scan", "weekly drift", "weekly rotation"]);
    const scan = rows.filter({ hasText: "morning scan" });
    await expect(scan).toContainText("report-researcher, next tomorrow 07:30");
    await expect(rows.filter({ hasText: "nightly backup check" })).toContainText("researcher, failed 9 h ago, next tomorrow 03:15");
    await expect(rows.filter({ hasText: "weekly rotation" })).toContainText("next Monday 06:00");
  });

  test("an off schedule shows no next run", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await page.getByRole("switch", { name: "Enabled" }).click();
    await expect(status(page)).toContainText("Off.");
    if (twoPanes(page)) await expect(page.getByTestId("trigger-row").filter({ hasText: "morning scan" })).toContainText(", off");
  });

  test("empty: says what goes here and has one action", async ({ page }) => {
    await page.goto("/schedules?scenario=empty&clock=frozen");
    const empty = page.getByTestId("empty-state");
    await expect(empty).toContainText("No schedules yet");
    await expect(empty.getByRole("button")).toHaveCount(1);
    await expect(page.getByRole("button", { name: "New schedule" })).toHaveCount(1);
  });

  test("errors: says what failed and offers to try again", async ({ page }) => {
    await page.goto("/schedules?scenario=errors&clock=frozen");
    const err = page.getByTestId("error-state");
    await expect(err).toContainText("The schedules did not load");
    await expect(err.getByRole("button", { name: "Try again" })).toBeVisible();
  });
});

test.describe("schedule detail", () => {
  test("opens in the order: status line, actions, what starts it, prompt, agent and limits, recent runs", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await expect(page.getByRole("heading", { level: 1, name: "morning scan" })).toBeVisible();
    await expect(status(page)).toHaveText("On. Last run 7 h ago, done. Next run tomorrow 07:30");
    const order = await page.locator(".trg-detail").evaluate((el) =>
      [...el.children].map((c) => (c.matches("[data-testid=status-line]") ? "status" : c.matches(".trg-actions") ? "actions" : (c.querySelector("h2")?.textContent ?? "?"))),
    );
    expect(order).toEqual(["status", "actions", "What starts it", "Prompt", "Agent and limits", "Recent runs"]);
    await expect(page.getByTestId("when-words")).toHaveText("Weekdays at 07:30, Europe/Berlin");
    await expect(cron(page)).toHaveValue("30 7 * * 1-5");
    await expect(zone(page)).toHaveValue("Europe/Berlin");
  });

  test("the next three runs are worked out here, as dates in the zone", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await expect(nextRuns(page)).toHaveText(["Thursday 17 Dec, 07:30", "Friday 18 Dec, 07:30", "Monday 21 Dec, 07:30"]);
  });

  test("the builder and the cron text stay in sync", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await choose(page, repeats(page), "Every week on");
    await expect(cron(page)).toHaveValue("30 7 * * 1");
    await expect(day(page, "Monday")).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByTestId("when-words")).toHaveText("Every Monday at 07:30, Europe/Berlin");
    await day(page, "Thursday").click();
    await expect(cron(page)).toHaveValue("30 7 * * 1,4");
    await expect(page.getByTestId("when-words")).toHaveText("Every Monday and Thursday at 07:30, Europe/Berlin");
    await page.getByRole("textbox", { name: "At" }).fill("08:15");
    await expect(cron(page)).toHaveValue("15 8 * * 1,4");
    // The text drives the builder the other way.
    await cron(page).fill("0 6 3 * *");
    await expect(repeats(page)).toContainText("Every month on");
    await expect(page.getByTestId("when-words")).toHaveText("On the 3rd of every month at 06:00, Europe/Berlin");
    await cron(page).fill("0 */4 * * *");
    await expect(page.getByTestId("when-words")).toHaveText("Every 4 hours, 00 minutes past, Europe/Berlin");
    await expect(nextRuns(page)).toHaveCount(3);
  });

  test("the days are seven toggles in one row; the only chosen day stays and says why", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-rotation"));
    await expect(cron(page)).toHaveValue("0 6 * * 1");
    const toggles = page.getByRole("group", { name: "Days of the week" }).getByRole("button");
    await expect(toggles).toHaveCount(7);
    const tops = await toggles.evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
    expect(new Set(tops).size).toBe(1);
    const box = await toggles.first().boundingBox();
    expect(Math.round(box!.width)).toBe(40);
    await expect(day(page, "Monday")).toHaveAttribute("aria-pressed", "true");
    await expect(day(page, "Monday")).toBeEnabled();
    await day(page, "Monday").click();
    await expect(page.getByText("Choose at least one day")).toBeVisible();
    await expect(cron(page)).toHaveValue("0 6 * * 1");
    await day(page, "Tuesday").click();
    await expect(page.getByText("Choose at least one day")).toHaveCount(0);
    await expect(cron(page)).toHaveValue("0 6 * * 1,2");
  });

  test("a cron the builder cannot show stays as text and says so", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await cron(page).fill("*/5 9-17 * * 1-5");
    await expect(page.getByTestId("builder-note")).toContainText("The builder cannot show this one, so it stays as text.");
    await expect(page.getByTestId("when-words")).toHaveText("Cron */5 9-17 * * 1-5, Europe/Berlin");
    await expect(nextRuns(page)).toHaveCount(3);
    await expect(cron(page)).toHaveValue("*/5 9-17 * * 1-5");
    await page.getByRole("button", { name: "Start again with the builder" }).click();
    await expect(cron(page)).toHaveValue("0 6 * * *");
    await expect(page.getByTestId("builder-note")).toHaveCount(0);
  });

  test("a wrong cron or time zone is marked, has no next runs and cannot be saved", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await cron(page).fill("61 6 * * *");
    await expect(page.getByText("The minute must be from 0 to 59").first()).toBeVisible();
    await expect(page.getByTestId("next-runs-none")).toContainText("They show once the cron and the time zone are valid.");
    await expect(save(page)).toHaveAttribute("aria-describedby", "trg-bar-reason");
    await cron(page).fill("30 7 * * 1-5");
    await zone(page).fill("Mars/Olympus");
    await expect(page.getByText("This is not a time zone the browser knows").first()).toBeVisible();
    await expect(page.getByTestId("next-runs-none")).toBeVisible();
    // 07:30 in New York is 12:30 UTC, half an hour after the frozen "now", so the first run is today.
    await zone(page).fill("America/New_York");
    await expect(nextRuns(page)).toHaveText(["Wednesday 16 Dec, 07:30", "Thursday 17 Dec, 07:30", "Friday 18 Dec, 07:30"]);
  });

  test("daylight saving: a time that does not exist runs right after the change", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    // 02:30 on 28 March 2027 does not exist in Berlin (clocks go from 02:00 to 03:00).
    await cron(page).fill("30 2 28 3 *");
    await expect(nextRuns(page).first()).toHaveText("Sunday 28 Mar 2027, 03:30");
    await expect(nextRuns(page).nth(1)).toHaveText("Tuesday 28 Mar 2028, 02:30");
    // In a zone without daylight saving the same cron keeps its time.
    await zone(page).fill("Asia/Kolkata");
    await expect(nextRuns(page).first()).toHaveText("Sunday 28 Mar 2027, 02:30");
  });

  test("create: name, when, agent and prompt @main", async ({ page }) => {
    await page.goto(frozen("/schedules"));
    await page.getByRole("button", { name: "New schedule" }).click();
    const dialog = page.getByRole("dialog", { name: "New schedule" });
    await expect(dialog).toBeVisible();
    // The agent is chosen once the list has loaded; a submit before that has no agent.
    await expect(dialog.getByRole("combobox", { name: "Agent" })).not.toHaveText("");
    await expect(dialog.getByTestId("next-runs").getByRole("listitem")).toHaveCount(3);
    await dialog.getByRole("button", { name: "Create schedule" }).click();
    await expect(dialog.getByText("Give it a name.").first()).toBeVisible();
    await dialog.getByRole("textbox", { name: "Name" }).fill("e2e schedule");
    await choose(page, dialog.getByRole("combobox", { name: "Repeats" }), "Weekdays");
    await dialog.getByRole("textbox", { name: "At" }).fill("09:05");
    await expect(dialog.getByRole("textbox", { name: "Cron" })).toHaveValue("5 9 * * 1-5");
    await dialog.getByRole("textbox", { name: "Prompt", exact: true }).fill("Say good morning on {{date}}");
    await dialog.getByRole("button", { name: "Create schedule" }).click();
    await expect(page).toHaveURL(/\/schedules\/sc-/);
    await expect(page.getByRole("heading", { level: 1, name: "e2e schedule" })).toBeVisible();
    await expect(status(page)).toContainText("On. No runs yet. Next run");
    await expect(cron(page)).toHaveValue("5 9 * * 1-5");
  });

  test("edit: the bar counts changes, Discard goes back, Save keeps them", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    const concurrent = page.getByRole("spinbutton", { name: "Runs at the same time" });
    await concurrent.fill("2");
    await page.getByRole("textbox", { name: "Prompt", exact: true }).fill("New prompt");
    await expect(bar(page)).toContainText("2 changes");
    await discard(page).click();
    await expect(bar(page)).toHaveCount(0);
    await expect(concurrent).toHaveValue("1");
    await cron(page).fill("0 8 * * 1-5");
    await expect(bar(page)).toContainText("1 change");
    await save(page).click();
    await expect(snackbar(page)).toContainText("Saved");
    await expect(bar(page)).toHaveCount(0);
    await expect(status(page)).toContainText("Next run tomorrow 08:00");
  });

  test("leaving with changes asks once", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await cron(page).fill("0 8 * * 1-5");
    await backToList(page, "weekly drift");
    const ask = alert(page, "Leave without saving?");
    await expect(ask).toContainText("1 unsaved change");
    await ask.getByRole("button", { name: "Keep editing" }).click();
    await expect(cron(page)).toHaveValue("0 8 * * 1-5");
    await backToList(page, "weekly drift");
    await alert(page, "Leave without saving?").getByRole("button", { name: "Leave" }).click();
    if (twoPanes(page)) await expect(page).toHaveURL(/sc-drift/);
    else await expect(page).toHaveURL(/\/schedules$/);
  });

  test("conflict from the stream: says who changed it, Keep mine saves over it", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await page.getByRole("textbox", { name: "Prompt", exact: true }).fill("My prompt");
    await outside(page, "schedule", "sc-scan", { cron: "0 9 * * 1-5" });
    const banner = page.getByRole("status").filter({ hasText: "Changed by helper session over MCP" });
    await expect(banner).toBeVisible();
    await banner.getByRole("button", { name: "Keep mine" }).click();
    await expect(banner).toHaveCount(0);
    await save(page).click();
    await expect(snackbar(page)).toContainText("Saved");
    await expect(page.getByRole("textbox", { name: "Prompt", exact: true })).toHaveValue("My prompt");
    // Their cron was not mine to drop: it stayed, because my edit was only the prompt.
    await expect(cron(page)).toHaveValue("0 9 * * 1-5");
  });

  test("conflict from a 409 on save: Use theirs takes it", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await page.getByRole("spinbutton", { name: "Runs at the same time" }).fill("3");
    await outside(page, "schedule", "sc-scan", { maxConcurrent: 2 }, false);
    await save(page).click();
    const banner = page.getByRole("status").filter({ hasText: "Changed by helper session over MCP" });
    await expect(banner).toBeVisible();
    await banner.getByRole("button", { name: "Use theirs" }).click();
    await expect(page.getByRole("spinbutton", { name: "Runs at the same time" })).toHaveValue("2");
    await expect(bar(page)).toHaveCount(0);
  });

  test("off and on: the switch, the status line and the list row agree", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    const sw = page.getByRole("switch", { name: "Enabled" });
    await sw.click();
    await expect(snackbar(page)).toContainText("Turned off");
    await expect(status(page)).toHaveText("Off. Last run 7 h ago, done. It does not run until you turn it on.");
    await snackbar(page).getByRole("button", { name: "Dismiss" }).click();
    await sw.click();
    await expect(status(page)).toContainText("On.");
    await expect(status(page)).toContainText("Next run tomorrow 07:30");
  });

  test("run now leads to its session", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await page.getByRole("button", { name: "Run now" }).click();
    const bubble = snackbar(page);
    await expect(bubble).toContainText("Run started");
    await bubble.getByRole("button", { name: "Open session" }).click();
    await expect(page).toHaveURL(/\/agents\/s-/);
  });

  test("a failed last run says why", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-backup"));
    await expect(page.getByRole("alert").filter({ hasText: "The last run failed" })).toContainText("could not start a session");
    await expect(status(page)).toContainText("Last run 9 h ago, failed");
  });

  test("delete names what stops", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-backup"));
    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    const ask = alert(page, "Delete nightly backup check?");
    await expect(ask).toContainText("stops it starting researcher runs: every day at 03:15, Europe/Berlin.");
    await ask.getByRole("button", { name: "Delete schedule" }).click();
    await expect(page).toHaveURL(/\/schedules$/);
    await expect(page.getByTestId("trigger-row").filter({ hasText: "nightly backup check" })).toHaveCount(0);
  });

  test("duplicate starts off", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-drift"));
    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Duplicate" }).click();
    const dialog = page.getByRole("dialog", { name: "Duplicate schedule" });
    await expect(dialog.getByRole("textbox", { name: "Name" })).toHaveValue("weekly drift copy");
    await dialog.getByRole("button", { name: "Create schedule" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "weekly drift copy" })).toBeVisible();
    await expect(status(page)).toContainText("Off.");
  });

  test("a very long name and prompt do not widen the page", async ({ page }) => {
    await page.goto(frozen("/schedules/sc-scan"));
    await outside(page, "schedule", "sc-scan", { name: "very-long-schedule-name-".repeat(8), prompt: "word ".repeat(300) });
    await expect(page.getByRole("heading", { level: 1 })).toContainText("very-long-schedule-name-");
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });

  test("no horizontal scroll at 320 px", async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await page.goto(frozen("/schedules/sc-scan"));
    await expect(page.getByRole("heading", { level: 1, name: "morning scan" })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
    expect(await page.locator("main").evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  });

  test("compact: text fields are 16 px so a phone does not zoom in", async ({ page }) => {
    test.skip(!compact(page), "compact only");
    await page.goto(frozen("/schedules/sc-scan"));
    for (const el of [cron(page), page.getByRole("textbox", { name: "Prompt", exact: true }), page.getByRole("textbox", { name: "Name", exact: true })]) {
      expect(await el.evaluate((e) => parseFloat(getComputedStyle(e).fontSize))).toBeGreaterThanOrEqual(16);
    }
  });
});

test.describe("keyboard only", () => {
  test("create a schedule, change its time and save, without a mouse", async ({ page }) => {
    await page.goto(frozen("/schedules"));
    await page.getByRole("button", { name: "New schedule" }).focus();
    await page.keyboard.press("Enter");
    const dialog = page.getByRole("dialog", { name: "New schedule" });
    await expect(dialog).toBeVisible();
    // The agent is chosen once the list has loaded; a submit before that has no agent.
    await expect(dialog.getByRole("combobox", { name: "Agent" })).not.toHaveText("");
    await tabTo(page, dialog.getByRole("textbox", { name: "Name" }));
    await page.keyboard.type("keyboard schedule");
    await tabTo(page, dialog.getByRole("textbox", { name: "Cron" }));
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.type("15 5 * * *");
    await expect(dialog.getByTestId("when-words")).toHaveText("Every day at 05:15, Europe/Berlin".replace("Europe/Berlin", (await dialog.getByRole("combobox", { name: "Time zone" }).inputValue())));
    await tabTo(page, dialog.getByRole("textbox", { name: "Prompt", exact: true }));
    await page.keyboard.type("Check things");
    await tabTo(page, dialog.getByRole("button", { name: "Create schedule" }));
    await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { level: 1, name: "keyboard schedule" })).toBeVisible();
    await tabTo(page, page.getByRole("spinbutton", { name: "Runs at the same time" }));
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.type("2");
    await tabTo(page, save(page));
    await page.keyboard.press("Enter");
    await expect(snackbar(page)).toContainText("Saved");
  });

  test("the days of the week work with the space bar", async ({ page, browserName }) => {
    test.skip(browserName === "webkit", "Safari does not tab to buttons without a system setting");
    await page.goto(frozen("/schedules/sc-rotation"));
    const tue = day(page, "Tuesday");
    await tabTo(page, tue);
    await page.keyboard.press("Space");
    await expect(cron(page)).toHaveValue("0 6 * * 1,2");
  });
});

for (const scheme of ["light", "dark"] as const) {
  test.describe(`axe ${scheme}`, () => {
    test.use({ colorScheme: scheme });
    const scan = async (page: Page) => {
      // Icons are text until their font is in; axe would read that text as the visible label.
      await page.evaluate(() => document.fonts.ready);
      const results = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
      expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`)).toEqual([]);
    };

    test("list", async ({ page }) => {
      await page.goto(frozen("/schedules"));
      await expect(page.getByTestId("trigger-row").first()).toBeVisible();
      await scan(page);
    });

    test("detail, a cron the builder cannot show, and a conflict", async ({ page }) => {
      await page.goto(frozen("/schedules/sc-backup"));
      await expect(page.getByRole("heading", { level: 1, name: "nightly backup check" })).toBeVisible();
      await scan(page);
      await cron(page).fill("*/5 9-17 * * 1-5");
      await outside(page, "schedule", "sc-backup", { maxConcurrent: 2 });
      await expect(page.getByRole("status").filter({ hasText: "Changed by" })).toBeVisible();
      await expect(page.getByTestId("builder-note")).toBeVisible();
      await scan(page);
    });

    test("create dialog", async ({ page }) => {
      await page.goto(frozen("/schedules"));
      await page.getByRole("button", { name: "New schedule" }).click();
      await expect(page.getByRole("dialog", { name: "New schedule" })).toBeVisible();
      await page.getByRole("button", { name: "Create schedule" }).click();
      await scan(page);
    });

    test("empty and error states", async ({ page }) => {
      await page.goto("/schedules?scenario=empty&clock=frozen");
      await expect(page.getByTestId("empty-state")).toBeVisible();
      await scan(page);
      await page.goto("/schedules?scenario=errors&clock=frozen");
      await expect(page.getByTestId("error-state")).toBeVisible();
      await scan(page);
    });
  });
}
