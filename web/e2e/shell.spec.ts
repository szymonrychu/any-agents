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
    const rail = page.getByRole("navigation", { name: /Main/ });
    const show = page.getByRole("button", { name: "Show Navigation" });
    await expect(rail.or(show)).toBeVisible();
    if (await show.isVisible()) await show.click();
    await rail.getByRole("link", { name: label }).click();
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

test("medium has the main rail with all eleven and no hamburger on a single lane", async ({ page }) => {
  test.skip(width(page) < 600 || width(page) >= 840, "medium only");
  await page.goto("/");
  await expect(page.getByRole("navigation", { name: "Main" }).getByRole("link")).toHaveCount(11);
  await expect(page.getByRole("button", { name: /(Show|Fold) Navigation/ })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Open navigation" })).toHaveCount(0);
});

test.describe("lanes and the global hamburger", () => {
  test.skip(({ viewport }) => viewport!.width < 600, "medium windows and up");

  const main = (page: Page) => page.getByRole("navigation", { name: "Main" });
  const hamburger = (page: Page) => page.getByRole("button", { name: /(Show|Fold) Navigation/ });

  test("collapsed shows only the innermost lane, the hamburger shows the main rail with Settings selected", async ({ page }) => {
    await page.goto("/settings/appearance");
    await expect(main(page)).toBeHidden();
    await expect(hamburger(page)).toHaveAttribute("aria-expanded", "false");
    await hamburger(page).click();
    await expect(hamburger(page)).toHaveAttribute("aria-expanded", "true");
    await expect(main(page)).toBeVisible();
    await expect(main(page).getByRole("link", { name: "Settings" })).toHaveAttribute("aria-current", "page");
    await hamburger(page).click();
    await expect(main(page)).toBeHidden();
  });

  test("the state survives navigation, and a single lane has no hamburger", async ({ page }) => {
    await page.goto("/settings/appearance");
    await hamburger(page).click();
    await page.getByRole("navigation", { name: "Kinds of settings" }).getByRole("link", { name: "Alerts" }).click();
    await expect(page).toHaveURL(/\/settings\/alerts/);
    await expect(hamburger(page)).toHaveAttribute("aria-expanded", "true");
    await expect(main(page)).toBeVisible();
    await main(page).getByRole("link", { name: "Queue" }).click();
    await expect(page).toHaveURL(/\/queue/);
    await expect(main(page)).toBeVisible();
    await expect(hamburger(page)).toHaveCount(0);
  });

  test("the expanded state survives a reload, and a collapse survives navigation", async ({ page }) => {
    await page.goto("/settings/appearance");
    await hamburger(page).click();
    await expect(main(page)).toBeVisible();
    await page.reload();
    await expect(hamburger(page)).toHaveAttribute("aria-expanded", "true");
    await expect(main(page)).toBeVisible();
    await hamburger(page).click();
    await expect(main(page)).toBeHidden();
    await page.getByRole("navigation", { name: "Kinds of settings" }).getByRole("link", { name: "Alerts" }).click();
    await expect(page).toHaveURL(/\/settings\/alerts/);
    await expect(hamburger(page)).toHaveAttribute("aria-expanded", "false");
    await page.reload();
    await expect(hamburger(page)).toHaveAttribute("aria-expanded", "false");
  });

  test("expanded lanes share one grid: the first tile of every lane has the same top", async ({ page }) => {
    await page.goto("/settings/modelconfigs");
    await expect(page.getByRole("navigation", { name: "Model configs", exact: true })).toBeVisible();
    await hamburger(page).click();
    await expect(main(page)).toBeVisible();
    await expect(page.getByRole("navigation", { name: "Model configs", exact: true }).getByRole("link").first()).toBeVisible();
    const tops = await page.locator(".rail-lane:visible").evaluateAll((lanes) => lanes.map((l) => Math.round(l.querySelector(".rail-tile")!.getBoundingClientRect().top)));
    expect(tops).toHaveLength(3);
    expect(new Set(tops).size).toBe(1);
  });

  test("tiles sit on one fixed grid across lanes and show their whole title", async ({ page }) => {
    await page.goto("/settings/agents");
    await hamburger(page).click();
    await expect(main(page)).toBeVisible();
    await expect(page.getByRole("navigation", { name: "Agents", exact: true }).locator(".rail-tile").nth(1)).toBeVisible();
    const lanes = await page.locator(".rail-lane:visible").evaluateAll((els) =>
      els.map((l) =>
        [...l.querySelectorAll<HTMLElement>(".rail-tile")]
          .filter((t) => !t.closest(".agents-new"))
          .map((t) => {
            const text = t.querySelector<HTMLElement>(".rail-tile__pill--text, .rail-tile__label");
            const top = Math.round(t.getBoundingClientRect().top - l.getBoundingClientRect().top);
            const h = Math.round(t.getBoundingClientRect().height);
            let clipped = false;
            let broken = false;
            if (text) {
              clipped = text.scrollHeight > text.clientHeight;
              text.style.overflowWrap = "normal";
              const range = document.createRange();
              range.selectNodeContents(text);
              const css = getComputedStyle(text);
              broken = range.getBoundingClientRect().width > text.clientWidth - parseFloat(css.paddingLeft) - parseFloat(css.paddingRight) + 0.5;
              text.style.overflowWrap = "";
            }
            return { top, h, clipped, broken };
          }),
      ),
    );
    expect(lanes.length).toBe(3);
    const all = lanes.flat();
    expect(new Set(all.map((t) => t.h)).size).toBe(1);
    const shared = Math.min(...lanes.map((l) => l.length));
    expect(shared).toBeGreaterThan(3);
    for (let i = 0; i < shared; i++) {
      const tops = lanes.map((l) => l[i]!.top);
      expect(Math.max(...tops) - Math.min(...tops)).toBeLessThanOrEqual(1);
    }
    expect(all.filter((t) => t.clipped)).toEqual([]);
    expect(all.filter((t) => t.broken)).toEqual([]);
  });

  test("the [ key toggles every lane and is ignored in text fields", async ({ page }) => {
    await page.goto("/settings/appearance");
    await expect(hamburger(page)).toBeVisible();
    await expect(main(page)).toBeHidden();
    await page.keyboard.press("[");
    await expect(main(page)).toBeVisible();
    await page.keyboard.press("[");
    await expect(main(page)).toBeHidden();
    await page.keyboard.press("[");
    await expect(main(page)).toBeVisible();
    await page.evaluate(() => {
      const i = document.createElement("input");
      i.id = "probe";
      document.body.append(i);
      i.focus();
    });
    await page.keyboard.press("[");
    await expect(main(page)).toBeVisible();
    await expect(page.locator("#probe")).toHaveValue("[");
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

test("list and detail: the lane stays beside the detail from 600 px, the menu modal holds it below", async ({ page }) => {
  // The agents list is the real one now (tree of sessions on the mock), no longer the two sample rows.
  await page.goto("/agents?clock=frozen");
  await page.getByRole("navigation", { name: "Agents list" }).getByRole("link", { name: /Library cleanup/ }).click();
  await expect(page).toHaveURL(/\/agents\/s-4k$/);
  const other = page.getByRole("navigation", { name: "Agents list" }).getByRole("link", { name: /Rotate Registry robot token/ });
  if (width(page) >= 600) {
    await expect(other).toBeVisible();
  } else {
    await expect(other).toBeHidden();
    await expect(page.getByRole("button", { name: /^Back to/ })).toHaveCount(0);
    await openMenu(page);
    await expect(page.getByRole("dialog", { name: "Navigation" }).getByRole("navigation", { name: "Agents list" }).getByRole("link", { name: /Library cleanup/ })).toHaveAttribute("aria-current", "page");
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
  const w = width(page);
  if (w < 600) await page.goto("/?clock=frozen");
  if (w >= 600) {
    await page.goto("/settings?clock=frozen");
    await expect(page.getByRole("button", { name: "Show Navigation" })).toBeVisible();
    const collapsed = (await tabNames(page, "Alerts")).filter((n) => !n.startsWith("Skip"));
    expect(collapsed).toHaveLength(2);
    expect(collapsed[0]).toBe("Show Navigation");
    expect(collapsed[1]).toMatch(/^Alerts/);
    await page.getByRole("button", { name: "Show Navigation" }).click();
    await page.getByRole("link", { name: "Skip to content" }).focus();
    const names = await tabNames(page, "Fold Navigation");
    const rail = names.filter((n) => /^(Fold Navigation|Dashboard|Agents|Messages|Queue|Webhooks|Schedules|RAG|Skills|Plugins|Specifications|Settings)\b/.test(n));
    expect(rail.map((n) => n.replace(/^Fold /, "").replace(/\s.*$/, ""))).toEqual(["Dashboard", "Agents", "Messages", "Queue", "Webhooks", "Schedules", "RAG", "Skills", "Plugins", "Specifications", "Settings", "Navigation"]);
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
