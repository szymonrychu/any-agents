import { expect, test as base } from "@playwright/test";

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
    // WebKit reports this harmless layout notice of the virtual list as an error
    page.on("pageerror", (e) => {
      if (!/ResizeObserver loop/.test(e.message)) problems.push(`pageerror: ${e.message}`);
    });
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

export const ROUTES = [
  "/",
  "/agents",
  "/agents/sample-1",
  "/agents/sample-1/review",
  "/webhooks",
  "/webhooks/github",
  "/webhooks/gitlab",
  "/schedules",
  "/schedules/weekly-rotation",
  "/rag",
  "/skills",
  "/plugins",
  "/plugins/pl-1",
  "/specifications",
  "/settings",
  "/settings/modelconfigs",
  "/settings/modelconfigs/kagent/claude-opus",
  "/settings/alerts",
  "/settings/matrix",
  "/queue",
  "/settings/queue",
  "/settings/activity",
  "/settings/appearance",
];

export const ENTRIES = ["Dashboard", "Agents", "Messages", "Queue", "Webhooks", "Schedules", "RAG", "Skills", "Plugins", "Specifications", "Settings"] as const;
export const BAR_ENTRIES = ["Dashboard", "Agents", "Messages", "Queue"];
