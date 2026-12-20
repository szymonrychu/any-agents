import type { Page } from "@playwright/test";

/** The mock backend on the page, for tests that step the world by hand. See src/api/mock/backend.ts. */
export interface MockHandle {
  tick(): void;
  api: { deleteSession(id: string): Promise<void> };
  setOffline(offline: boolean): void;
  renameSkillTool(server: string, name: string, to: string): void;
  sim: { spawnFromSchedule(): void };
  /** A helper session changes a webhook or a schedule; `announce: false` keeps the event stream silent. */
  editTriggerOutside(kind: "webhook" | "schedule", id: string, patch: Record<string, unknown>, who?: string, announce?: boolean): void;
}

declare global {
  interface Window {
    __anyAgentsMock?: MockHandle;
  }
}

export async function ticks(page: Page, n: number): Promise<void> {
  await page.evaluate((count) => {
    for (let i = 0; i < count; i++) window.__anyAgentsMock!.tick();
  }, n);
}

export async function mock<T>(page: Page, fn: (m: MockHandle) => T): Promise<void> {
  await page.evaluate(`(${fn.toString()})(window.__anyAgentsMock)`);
}

/** Press Tab until the focused element's accessible text matches, at most `max` times. Keyboard-only navigation. */
export async function tabTo(page: Page, match: RegExp, max = 80): Promise<void> {
  for (let i = 0; i < max; i++) {
    const text = await page.evaluate(() => {
      const el = document.activeElement as HTMLElement | null;
      const inner = el?.shadowRoot?.activeElement as HTMLElement | null | undefined;
      const labelled = (el as HTMLInputElement | null)?.labels?.[0]?.textContent?.trim();
      return [el?.getAttribute("aria-label"), el?.getAttribute("label"), labelled, el?.textContent?.trim(), inner?.getAttribute("aria-label")]
        .filter(Boolean)
        .join(" ");
    });
    if (match.test(text)) return;
    await page.keyboard.press("Tab");
  }
  throw new Error(`tabTo: ${match} was not reached by Tab`);
}
