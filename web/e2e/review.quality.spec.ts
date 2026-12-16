import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { REGISTRY, REVIEW, expect, file, firstChangedLine, openReview, test } from "./review.fixtures";

const AXE_TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"];

async function violations(page: Page) {
  const results = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
  return results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`);
}

for (const scheme of ["light", "dark"] as const) {
  test.describe(`review accessibility, ${scheme}`, () => {
    test.use({ colorScheme: scheme });

    test("the review screen has no axe violations", async ({ page }) => {
      await openReview(page);
      await page.waitForTimeout(400);
      expect(await violations(page)).toEqual([]);
    });

    test("with a comment open, a folded file and the dialogs", async ({ page }) => {
      await openReview(page);
      await firstChangedLine(page, REGISTRY).click();
      await expect(page.getByRole("form", { name: /^Comment on/ })).toBeVisible();
      await animationsDone(page);
      expect(await violations(page)).toEqual([]);
      await page.keyboard.press("Escape");
      await page.getByRole("button", { name: "Send back" }).click();
      await expect(page.getByRole("dialog", { name: "Send back" })).toBeVisible();
      await animationsDone(page);
      expect(await violations(page)).toEqual([]);
    });
  });
}

/** Axe reads colors, so it must not run while something fades or slides in. */
async function animationsDone(page: Page) {
  await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => undefined))));
}

test.describe("review layout", () => {
  test("no horizontal page scroll at 320 px", async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await openReview(page);
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(over).toBeLessThanOrEqual(0);
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeVisible();
  });

  test("the targets of the bar and the Viewed checkbox are 48 px on a phone", async ({ page }, info) => {
    test.skip(!info.project.name.startsWith("phone") && info.project.name !== "webkit-390", "touch sizes");
    await openReview(page);
    for (const loc of [page.getByRole("button", { name: "Approve and push" }), page.getByRole("button", { name: "Send back" }), file(page, REGISTRY).locator("label.ui-choice")]) {
      const box = await loc.boundingBox();
      expect(box!.height).toBeGreaterThanOrEqual(47.5);
    }
  });

  test("a session without changes says so", async ({ page }) => {
    await page.goto("/agents/s-nope/review?clock=frozen");
    await expect(page.getByText(/no changes|not found|could not/i).first()).toBeVisible();
    expect(await violations(page)).toEqual([]);
  });
});

test.describe("review at scale", () => {
  test("100 files and 10,000 lines render lazily", async ({ page }) => {
    await page.addInitScript(() => {
      let handle: unknown;
      Object.defineProperty(window, "__anyAgentsMock", {
        configurable: true,
        get: () => handle,
        set: (m: MockHandleLike) => {
          handle = m;
          const cs = m.core.world.changeSets.get("s-registry")!;
          const files: Record<string, unknown>[] = [];
          const versions = new Map<string, unknown>();
          let additions = 0;
          for (let f = 0; f < 100; f++) {
            const path = `services/svc-${String(f).padStart(3, "0")}/config.yaml`;
            const old: string[] = [];
            const next: string[] = [];
            let changed = 0;
            for (let i = 0; i < 100; i++) {
              old.push(`key_${i}: value-${f}-${i}`);
              if (i % 10 === 5) {
                next.push(`key_${i}: changed-${f}-${i}`);
                changed++;
              } else next.push(`key_${i}: value-${f}-${i}`);
            }
            additions += changed;
            files.push({ path, oldPath: path, status: "modified", additions: changed, deletions: changed, binary: false, generated: false, tooLarge: false });
            versions.set(path, { path, oldPath: path, oldText: old.join("\n") + "\n", newText: next.join("\n") + "\n" });
          }
          m.core.world.changeSets.set("s-registry", { ...cs, files, additions, deletions: additions });
          m.core.world.fileVersions.set("s-registry", versions);
        },
      });
      interface MockHandleLike {
        core: { world: { changeSets: Map<string, Record<string, unknown>>; fileVersions: Map<string, unknown> } };
      }
    });
    await page.goto(REVIEW);
    await expect(page.getByText(/^0 of 100 viewed$/).first()).toBeVisible();
    await expect(page.locator("section.diff-file")).toHaveCount(100);
    await expect(page.locator("section.diff-file table.diff").first()).toBeVisible();
    // Only what is near the screen has a body; the rest stays a header.
    const bodies = await page.locator("section.diff-file table.diff").count();
    expect(bodies).toBeLessThan(40);
    expect(await page.evaluate(() => document.getElementsByTagName("*").length)).toBeLessThan(45_000);
    // Scrolling to the end brings the last file's body in.
    const last = page.locator('section.diff-file[data-path="services/svc-099/config.yaml"] table.diff');
    await expect
      .poll(async () => {
        await page.locator(".review__scroll").evaluate((el) => el.scrollTo(0, el.scrollHeight));
        return last.count();
      })
      .toBe(1);
    // Still usable at the end: v marks the file under the top as viewed.
    await page.getByRole("heading", { level: 1, name: "Review changes" }).focus();
    await page.keyboard.press("v");
    await expect(page.getByText(/^1 of 100 viewed$/).first()).toBeVisible();
  });
});


