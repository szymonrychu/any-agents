import type { Page } from "@playwright/test";
import { ENTRIES, BAR_ENTRIES, expect, test } from "./fixtures";

const width = (page: Page) => page.viewportSize()!.width;

async function openMenu(page: Page) {
  await page.getByRole("button", { name: "Open navigation" }).click();
  await expect(page.getByRole("dialog", { name: "Navigation" })).toBeVisible();
}

async function goTo(page: Page, label: string) {
  if (width(page) < 600 && !BAR_ENTRIES.includes(label)) {
    await openMenu(page);
    await page.getByRole("dialog", { name: "Navigation" }).getByRole("link", { name: label }).click();
  } else {
    await page.getByRole("navigation", { name: /Main/ }).getByRole("link", { name: label }).click();
  }
}

test("all 11 entries are reachable and move focus to the heading @main", async ({ page }) => {
  await page.goto("/");
  for (const label of ENTRIES.slice(1)) {
    await goTo(page, label);
    await expect(page).toHaveTitle(new RegExp(label === "Dashboard" ? "Dashboard" : label));
    await expect(page.locator("h1")).toBeFocused();
  }
});

test("compact shows a bar of four and a menu with all eleven", async ({ page }) => {
  test.skip(width(page) >= 600, "compact only");
  await page.goto("/");
  await expect(page.getByRole("navigation", { name: "Main" }).getByRole("link")).toHaveCount(4);
  await openMenu(page);
  await expect(page.getByRole("dialog", { name: "Navigation" }).getByRole("link")).toHaveCount(11);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog", { name: "Navigation" })).toBeHidden();
});

test("medium has a thin rail with all eleven and the navigation toggle", async ({ page }) => {
  test.skip(width(page) < 600 || width(page) >= 840, "medium only");
  await page.goto("/");
  const rail = page.getByRole("navigation", { name: "Main" });
  await expect(rail.getByRole("link")).toHaveCount(11);
  await expect(page.getByRole("button", { name: /(Show|Fold) Navigation/ })).toHaveAttribute("aria-expanded", "false");
  await expect(page.getByRole("button", { name: "Open navigation" })).toHaveCount(0);
});

test.describe("rail modes", () => {
  test.skip(({ viewport }) => viewport!.width < 840, "expanded windows and up");

  const railWidth = (page: Page) =>
    page.locator("m3e-nav-rail").evaluate((el) => Math.round(el.getBoundingClientRect().width));
  // The rail animates between widths.
  const expectRail = (page: Page, w: number) => expect.poll(() => railWidth(page)).toBe(w);

  test("thin on load, the Navigation toggle expands it, the next navigation folds it", async ({ page }) => {
    await page.goto("/");
    await expectRail(page, 96);
    const toggle = page.getByRole("button", { name: /(Show|Fold) Navigation/ });
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    const controls = await toggle.getAttribute("aria-controls");
    expect(controls).toBeTruthy();
    await expect(page.locator(`[id="${controls}"]`)).toBeVisible();
    await toggle.click();
    await expectRail(page, 220);
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Queue" }).click();
    await expectRail(page, 96);
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await toggle.click();
    await page.reload();
    await expectRail(page, 96);
  });

  test("the [ key toggles thin and expanded and is ignored in text fields", async ({ page }) => {
    await page.goto("/settings/appearance");
    await expectRail(page, 96);
    await page.keyboard.press("[");
    await expectRail(page, 220);
    await page.keyboard.press("[");
    await expectRail(page, 96);
    await page.keyboard.press("[");
    await expectRail(page, 220);
    await page.evaluate(() => {
      const i = document.createElement("input");
      i.id = "probe";
      document.body.append(i);
      i.focus();
    });
    await page.keyboard.press("[");
    await expectRail(page, 220);
  });
});

test("skip link jumps to the main content", async ({ page, browserName }) => {
  test.skip(browserName === "webkit", "Safari does not tab to links without a system setting");
  await page.goto("/");
  await expect(page.locator("h1")).toBeVisible();
  await page.keyboard.press("Tab");
  await expect(page.getByRole("link", { name: "Skip to content" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.locator("#main")).toBeFocused();
});

test("list and detail: two panes when wide, one with a back button when narrow", async ({ page }) => {
  // The agents list is the real one now (tree of sessions on the mock), no longer the two sample rows.
  await page.goto("/agents?clock=frozen");
  await page.getByRole("treeitem", { name: /Library cleanup/ }).click();
  await expect(page).toHaveURL(/\/agents\/s-4k$/);
  const other = page.getByRole("treeitem", { name: /Rotate Registry robot token/ });
  if (width(page) >= 840) {
    await expect(other).toBeVisible();
  } else {
    await expect(other).toBeHidden();
    await page.getByRole("button", { name: "Back to the list" }).click();
    await expect(other).toBeVisible();
  }
});

test("inputs are 16 px so phones do not zoom", async ({ page }) => {
  await page.goto("/settings/appearance");
  const size = await page.locator("input[type=color]").evaluate((el) => parseFloat(getComputedStyle(el).fontSize));
  expect(size).toBeGreaterThanOrEqual(16);
});

test("unknown address shows a calm not-found page", async ({ page }) => {
  await page.goto("/nowhere");
  await expect(page.getByRole("heading", { name: "This page does not exist" })).toBeVisible();
});

/** Names of the focused control, host first: the label of a button or the text of a destination. */
async function focusedName(page: Page): Promise<string> {
  return page.evaluate(() => {
    const e = document.activeElement as HTMLElement | null;
    return (e?.getAttribute("aria-label") || e?.textContent || "").replace(/\s+/g, " ").trim();
  });
}

async function tabNames(page: Page, until: string, max = 20): Promise<string[]> {
  const seen: string[] = [];
  for (let i = 0; i < max; i++) {
    await page.keyboard.press("Tab");
    const name = await focusedName(page);
    seen.push(name);
    if (name.includes(until)) break;
  }
  return seen;
}

test("every destination and control of the navigation is a Tab stop, in visual order", async ({ page, browserName }) => {
  test.skip(browserName === "webkit", "Safari does not tab to links by default");
  await page.goto("/?clock=frozen");
  const w = width(page);
  if (w >= 600) {
    await expect(page.getByRole("button", { name: /(Show|Fold) Navigation/ })).toBeVisible();
    const names = await tabNames(page, "Settings");
    const rail = names.filter((n) => !n.startsWith("Skip") && /^((?:Show|Fold) Navigation|Dashboard|Agents|Messages|Queue|Webhooks|Schedules|RAG|Skills|Plugins|Specifications|Settings)\b/.test(n));
    expect(rail.map((n) => n.replace(/^(?:Show|Fold) /, "").replace(/\s.*$/, ""))).toEqual(["Navigation", "Dashboard", "Agents", "Messages", "Queue", "Webhooks", "Schedules", "RAG", "Skills", "Plugins", "Specifications", "Settings"]);
  } else if (w < 600) {
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Dashboard" }).focus();
    const names = [await focusedName(page)];
    for (let i = 0; i < 3; i++) {
      await page.keyboard.press("Tab");
      names.push(await focusedName(page));
    }
    expect(names.map((n) => n.split(" ")[0])).toEqual(["Dashboard", "Agents", "Messages", "Queue"]);
    await openMenu(page);
    const menu: string[] = [];
    for (let i = 0; i < 13; i++) {
      await page.keyboard.press("Tab");
      menu.push((await focusedName(page)).split(" ")[0]!);
    }
    for (const l of ["Dashboard", "Agents", "Messages", "Queue", "Webhooks", "Schedules", "RAG", "Skills", "Plugins", "Specifications", "Settings"]) expect(menu).toContain(l);
    expect(menu.indexOf("Dashboard")).toBeLessThan(menu.indexOf("Settings"));
  }
});
