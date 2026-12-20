import type { Locator, Page } from "@playwright/test";

export const width = (page: Page) => page.viewportSize()!.width;
export const compact = (page: Page) => width(page) < 600;
export const twoPanes = (page: Page) => width(page) >= 840;

/** A list or detail of the mock world that does not move. */
export const frozen = (path: string, extra = "") => `${path}?clock=frozen${extra}`;

/** A helper session changes a trigger over MCP. */
export async function outside(page: Page, kind: "webhook" | "schedule", id: string, patch: Record<string, unknown>, announce = true) {
  await page.evaluate(([k, i, p, a]) => window.__anyAgentsMock!.editTriggerOutside(k as "webhook", i as string, p as Record<string, unknown>, "helper session", a as boolean), [kind, id, patch, announce] as const);
}

export const bar = (page: Page) => page.getByRole("region", { name: "Unsaved changes" });
export const save = (page: Page) => bar(page).getByRole("button", { name: "Save", exact: true });
export const discard = (page: Page) => bar(page).getByRole("button", { name: "Discard", exact: true });
export const snackbar = (page: Page) => page.getByRole("group", { name: "Notification" });
export const status = (page: Page) => page.getByTestId("status-line");

/** Presses Tab until `target` has focus. Fails loudly, with the number of steps, when it never does. */
export async function tabTo(page: Page, target: Locator, max = 80) {
  for (let i = 0; i < max; i++) {
    if (await target.evaluate((el) => el === document.activeElement || el.contains(document.activeElement) || (el.shadowRoot?.contains(document.activeElement) ?? false)).catch(() => false)) return i;
    await page.keyboard.press("Tab");
  }
  throw new Error(`Tab never reached ${target}`);
}

/**
 * An alert dialog of the ui kit (Material dialog with `alert`). Its role sits in the element's shadow tree and its
 * content in the light tree, so the host is the scope; the role and name are checked once in `alertRole`.
 */
export const alert = (page: Page, title: string) => page.locator(`m3e-dialog[aria-label="${title}"]`);
export const alertRole = (page: Page, title: string) => page.getByRole("alertdialog", { name: title });

/** On a phone the lanes sit in the navigation modal: opens it when this lane is not on the page, and returns the lane. */
export async function inLane(page: Page, nav: Locator): Promise<Locator> {
  if (compact(page) && !(await nav.first().isVisible()) && !(await page.getByRole("dialog", { name: "Navigation" }).isVisible())) {
    await page.getByRole("button", { name: "Open navigation" }).click();
  }
  return nav;
}

/** The hamburger of the lanes: "Show Navigation" from 600 px, the app bar menu below. */
export const showLanes = (page: Page) => page.getByRole("button", { name: compact(page) ? "Open navigation" : "Show Navigation" }).click();

export const projectTrigger = (page: Page) => page.getByRole("button", { name: /^Project, / });

/** Picks a project in the switcher; on a wide window with the rail folded it shows the rail first. */
export async function chooseProject(page: Page, name: string) {
  const shown = await projectTrigger(page).waitFor({ timeout: 3000 }).then(() => true, () => false);
  if (!shown && !compact(page)) await showLanes(page);
  await projectTrigger(page).click();
  await page.getByRole("menuitem", { name, exact: true }).click();
}
