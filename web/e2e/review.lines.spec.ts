import { expect, openReview, test } from "./review.fixtures";

test.use({ deviceScaleFactor: 2 });

// Playwright requires the destructuring pattern for the fixtures argument, even when no fixture is used.
// eslint-disable-next-line no-empty-pattern
test.beforeEach(({}, testInfo) => {
  test.skip(!["phone-390", "phone-360"].includes(testInfo.project.name), "the baselines are checked on phones at device pixel ratio 2");
});

test("line numbers sit on the baseline of their code at device pixel ratio 2", async ({ page }) => {
  await openReview(page);
  await page.locator("table.diff td.diff-code").first().waitFor({ state: "attached" });
  const rows = await page.evaluate(() => {
    const top = (node: Node) => {
      const r = document.createRange();
      r.selectNodeContents(node);
      return r.getBoundingClientRect();
    };
    const out: { n: string; number: number; code: number }[] = [];
    for (const tr of document.querySelectorAll("table.diff tr.diff-line")) {
      const code = tr.querySelector("td.diff-code");
      const numbers = [...tr.querySelectorAll<HTMLElement>(".diff-lineno")].filter((e) => e.textContent?.trim() && e.getBoundingClientRect().width > 0);
      const num = numbers[0];
      if (!code || !num) continue;
      const nb = top(num);
      const cb = top(code);
      if (nb.height === 0 || cb.height === 0) continue;
      out.push({ n: num.textContent!.trim(), number: nb.top, code: cb.top });
    }
    return out;
  });
  expect(rows.length).toBeGreaterThan(5);
  for (const r of rows) expect(Math.abs(r.number - r.code), `line ${r.n}`).toBeLessThanOrEqual(0.5);
});
