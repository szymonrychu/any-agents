import { expect, test as base } from "@playwright/test";
import type { Page } from "@playwright/test";

declare global {
  interface Window {
    __csp?: string[];
  }
}

/** Every test fails on a console error, a page error or a content security policy violation. */
export const test = base.extend({
  page: async ({ page }, provide) => {
    const problems: string[] = [];
    page.on("console", (m) => {
      if (m.type() === "error") problems.push(`console: ${m.text()}`);
    });
    page.on("pageerror", (e) => problems.push(`pageerror: ${e.message}`));
    await page.addInitScript(() => {
      document.addEventListener("securitypolicyviolation", (e) => {
        (window.__csp ??= []).push(`${e.violatedDirective} ${e.blockedURI}`);
      });
    });
    await provide(page);
    const csp = await page.evaluate(() => window.__csp ?? []).catch(() => []);
    expect(csp, "CSP violations").toEqual([]);
    expect(problems, "console problems").toEqual([]);
  },
});

export { expect };

export const SESSION = "s-registry";
export const REVIEW = `/agents/${SESSION}/review?clock=frozen`;

/** The slice of the mock backend that tests drive. It is exposed on window by the mock itself. */
export interface MockHandle {
  sim: { addCommit(sessionId: string, who: "git" | "agent", hiddenParts?: number, lost?: number): void; addLfsFiles(sessionId: string): void; announceForge(id: string): void };
  core: {
    world: {
      changeSets: Map<string, Record<string, unknown> & { status: string; version: number }>;
      fileVersions: Map<string, Map<string, unknown>>;
    };
    emit(event: unknown, actor: unknown): void;
    actor(kind: string, name: string): unknown;
  };
  setOffline(offline: boolean): void;
}

export const isWide = (page: Page) => (page.viewportSize()?.width ?? 0) >= 840;

export async function openReview(page: Page, path = REVIEW) {
  await page.goto(path);
  await expect(page.getByRole("heading", { level: 1, name: "Review changes" })).toBeVisible();
  await expect(page.locator("section.diff-file").first()).toBeVisible();
}

export function file(page: Page, path: string) {
  return page.locator(`section.diff-file[data-path="${path}"]`);
}

export const REGISTRY = "deploy/registry/values/registry.yaml";
export const CI = "deploy/registry/values/robots/ci.yaml";
export const LOCK = "deploy/registry/deploy.lock";
export const LEGACY = "deploy/registry/values/legacy-robot-token.yaml";
export const RUNBOOK = "docs/runbooks/registry-robot-rotation.md";

export async function progress(page: Page) {
  return page.getByText(/^\d+ of \d+ viewed$/).first();
}

export async function markViewed(page: Page, path: string) {
  await file(page, path).getByRole("checkbox", { name: "Viewed" }).click();
}

/** Waits for the scroll area to stop moving (the spring that brings the next file to the top). */
export async function settled(page: Page) {
  await page.waitForTimeout(150);
  let last = -1;
  let still = 0;
  for (let i = 0; i < 60 && still < 3; i++) {
    const now = await page.locator(".review__scroll").evaluate((el) => el.scrollTop);
    still = now === last ? still + 1 : 0;
    last = now;
    await page.waitForTimeout(60);
  }
}

/** The first changed line number button of a file. */
export function firstChangedLine(page: Page, path: string) {
  return file(page, path).locator("td.diff-gutter-insert .diff-lineno--button, td.diff-gutter-delete .diff-lineno--button").first();
}
