import { CI, REGISTRY, LEGACY, LOCK, RUNBOOK, SESSION, expect, file, firstChangedLine, isWide, markViewed, openReview, progress, settled, test } from "./review.fixtures";
import type { MockHandle } from "./review.fixtures";

// The order of the tree: alphabetical, folders before the files of their parent.
const ALL = [CI, LEGACY, REGISTRY, LOCK, "deploy/registry/deploy.yaml.gotmpl", RUNBOOK];

test.describe("review", () => {
  // Playwright requires the destructuring pattern for the fixtures argument, even when no fixture is used.
  // eslint-disable-next-line no-empty-pattern
  test.beforeEach(({}, testInfo) => {
    test.skip(!["desktop-1440", "phone-390", "webkit-390"].includes(testInfo.project.name), "flows run at 390 and 1440");
  });

  test("shows the target, folds what is not worth reading and says why", async ({ page }) => {
    await openReview(page);
    await expect(page.locator(".review-bar__target")).toHaveText("Pushes 2 commits to example-org/deploy, branch agents/rotate-registry-robot");
    const order = await page.locator("section.diff-file").evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.path));
    expect(order).toEqual(ALL);
    await expect(await progress(page)).toHaveText("0 of 6 viewed");
    await expect(file(page, LOCK).locator("table.diff")).toBeVisible();
    await expect(file(page, LEGACY).getByText("Deleted file")).toBeVisible();
    await expect(file(page, CI).getByText("Renamed from deploy/registry/values/robot-ci.yaml")).toBeVisible();
    await expect(file(page, REGISTRY).locator("table.diff")).toBeVisible();
  });

  test("view all files and approve @main", async ({ page }) => {
    await openReview(page);
    const send = page.getByRole("button", { name: "Send back" });
    await expect(send).toBeVisible();
    for (const [i, path] of ALL.entries()) {
      await markViewed(page, path);
      await expect(await progress(page)).toHaveText(`${i + 1} of 6 viewed`);
      await settled(page);
    }
    await expect(page.getByTestId("review-status")).toContainText("6 of 6 viewed");
    await page.getByRole("button", { name: "Approve and push" }).click();
    await expect(page.getByRole("dialog", { name: /not viewed/ })).toHaveCount(0);
    await expect(page.getByText("Approved and pushed", { exact: true }).first()).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/agents/${SESSION}$`));
  });

  test("marking a file viewed folds it and brings the next file to the top", async ({ page }) => {
    await openReview(page);
    await markViewed(page, CI);
    await expect(file(page, CI)).toHaveAttribute("data-folded", "");
    // The spring starts once the next patch is in; it ends with the next file at the top of the scroll area.
    await expect
      .poll(() =>
        page.evaluate((p) => {
          const sc = document.querySelector(".review__scroll")!;
          const top = Math.abs(document.querySelector(`section.diff-file[data-path="${p}"]`)!.getBoundingClientRect().top - sc.getBoundingClientRect().top);
          return sc.scrollTop >= sc.scrollHeight - sc.clientHeight - 2 ? 0 : top;
        }, LEGACY),
      )
      .toBeLessThan(4);
  });

  test("comment on a line, edit it, delete one, and send back", async ({ page }) => {
    await openReview(page);
    const wide = isWide(page);
    // Sending back with nothing to say is not possible.
    await page.getByRole("button", { name: "Send back" }).click();
    const sheet = page.getByRole("dialog", { name: "Send back" });
    await expect(sheet.getByRole("button", { name: "Send back" })).toBeDisabled();
    await sheet.getByRole("button", { name: "Cancel" }).click();
    await expect(sheet).toHaveCount(0);

    await firstChangedLine(page, REGISTRY).click();
    const composer = page.getByRole("form", { name: /Comment on removed line 77/ });
    await expect(composer).toBeVisible();
    if (!wide) await expect(page.getByRole("dialog", { name: "Comment" })).toBeVisible();
    await composer.getByRole("textbox", { name: "Comment" }).fill("Why 15 minutes?");
    await composer.getByRole("button", { name: "Add comment" }).click();
    await expect(page.getByRole("article", { name: "Comment on line 77" })).toContainText("Why 15 minutes?");
    await expect(page.getByRole("button", { name: "Send back (1 comment)" })).toBeVisible();

    // Edit.
    await page.getByRole("button", { name: "Edit comment on line 77" }).click();
    const edit = page.getByRole("form", { name: /Edit comment/ });
    await edit.getByRole("textbox", { name: "Comment" }).fill("Why 15 minutes and not 10?");
    await edit.getByRole("button", { name: "Save comment" }).click();
    await expect(page.getByRole("article").filter({ hasText: "not 10?" })).toBeVisible();
    await expect(page.getByRole("article")).toHaveCount(1);

    // A second comment, deleted again.
    await file(page, REGISTRY).locator("td.diff-gutter-insert .diff-lineno--button").nth(1).click();
    const second = page.getByRole("form", { name: /^Comment on/ });
    await second.getByRole("textbox", { name: "Comment" }).fill("Remove me");
    await second.getByRole("button", { name: "Add comment" }).click();
    await expect(page.getByRole("article")).toHaveCount(2);
    await page.getByRole("button", { name: /Delete comment on line/ }).last().click();
    await expect(page.getByRole("article")).toHaveCount(1);

    await page.getByRole("button", { name: "Send back (1 comment)" }).click();
    const sb = page.getByRole("dialog", { name: "Send back" });
    await expect(sb).toContainText("Why 15 minutes and not 10?");
    await sb.getByRole("textbox", { name: "Note to the agent" }).fill("Please explain the timeout.");
    await sb.getByRole("button", { name: "Send back" }).click();
    await expect(page.getByText("Sent back", { exact: true }).first()).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/agents/${SESSION}$`));
  });

  test("approving with files not viewed asks once", async ({ page }) => {
    await openReview(page);
    await markViewed(page, CI);
    await settled(page);
    await page.getByRole("button", { name: "Approve and push" }).click();
    const dialog = page.getByRole("dialog", { name: "5 files not viewed yet" });
    // Its buttons are slotted into the Material dialog, so they are found on the page, not inside the dialog role.
    await expect(dialog).toBeVisible();
    await page.getByRole("button", { name: "Keep reviewing" }).click();
    await expect(dialog).toBeHidden();
    await expect(page).toHaveURL(/review/);
    await page.getByRole("button", { name: "Approve and push" }).click();
    await page.locator("m3e-dialog[open]").getByRole("button", { name: "Approve and push" }).click();
    await expect(page.getByText("Approved and pushed", { exact: true }).first()).toBeVisible();
  });

  test("a new commit while open turns approving off until the new version is shown @main", async ({ page }) => {
    await openReview(page);
    // A comment on the runbook, then the runbook and registry.yaml are marked viewed.
    await file(page, RUNBOOK).locator("td.diff-gutter-insert .diff-lineno--button").first().click();
    const form = page.getByRole("form", { name: /^Comment on/ });
    await form.getByRole("textbox", { name: "Comment" }).fill("Mention the old token");
    await form.getByRole("button", { name: "Add comment" }).click();
    await expect(page.getByRole("article")).toHaveCount(1);
    await markViewed(page, CI);
    await settled(page);
    await markViewed(page, RUNBOOK);
    await expect(await progress(page)).toHaveText("2 of 6 viewed");

    await page.evaluate((sid) => {
      (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.sim.addCommit(sid, "git");
    }, SESSION);

    await expect(page.getByText(/The agent added 1 commit/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve and push" })).toHaveCount(0);
    // The old change stays on screen as it was, with its comment, until the person asks for the new one.
    await expect(file(page, RUNBOOK)).toHaveAttribute("data-folded", "");
    await expect(await progress(page)).toHaveText("2 of 6 viewed");
    await page.getByRole("button", { name: "Show new version" }).click();
    await expect(page.getByText(/The agent added 1 commit/)).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeEnabled();
    // Viewed stays only for the file that did not change.
    await expect(await progress(page)).toHaveText("1 of 6 viewed");
    await expect(file(page, CI)).toHaveAttribute("data-folded", "");
    await expect(file(page, RUNBOOK)).not.toHaveAttribute("data-folded", "");
    // Comments belong to the change they were made on; the runbook, which changed, is not viewed any more.
    await expect(page.getByRole("article")).toHaveCount(0);
  });

  test("approve sends exactly the head on screen, hidden parts need the tick, a moved head is refused @main", async ({ page }) => {
    await openReview(page);
    for (const f of ALL) await markViewed(page, f);
    await page.evaluate((sid) => {
      const m = (window as unknown as { __anyAgentsMock: MockHandle & { api: { approveChangeSet(s: string, i: unknown): Promise<unknown> }; core: { world: { changeSets: Map<string, { headSha: string }> } } } }).__anyAgentsMock;
      const w = window as unknown as { __sent?: unknown[] };
      w.__sent = [];
      const real = m.api.approveChangeSet.bind(m.api);
      m.api.approveChangeSet = (s, i) => {
        w.__sent!.push(i);
        return real(s, i);
      };
      m.sim.addCommit(sid, "git", 2);
    }, SESSION);
    await expect(page.getByText(/The agent added 1 commit/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve and push" })).toHaveCount(0);
    await page.getByRole("button", { name: "Show new version" }).click();
    await expect(page.getByRole("group", { name: "Hidden parts" })).toContainText("robot-ci.yaml, line 12");
    await expect(page.getByRole("group", { name: "Hidden parts" })).toContainText("looks like a secret on purpose");
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeDisabled();
    await page.getByRole("checkbox", { name: "I know 2 parts are hidden" }).check();
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeEnabled();
    // A new head asks again.
    await page.evaluate((sid) => (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.sim.addCommit(sid, "git", 2), SESSION);
    await page.getByRole("button", { name: "Show new version" }).click();
    await expect(page.getByRole("checkbox", { name: "I know 2 parts are hidden" })).not.toBeChecked();
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeDisabled();
    // A head that moved after the screen was shown is refused, and nothing is retried.
    const head = await page.evaluate((sid) => (window as unknown as { __anyAgentsMock: { core: { world: { changeSets: Map<string, { headSha: string }> } } } }).__anyAgentsMock.core.world.changeSets.get(sid)!.headSha, SESSION);
    await page.getByRole("checkbox", { name: "I know 2 parts are hidden" }).check();
    await page.evaluate((sid) => (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.sim.addCommit(sid, "git", 2), SESSION);
    await expect(page.getByText(/The agent added 1 commit/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve and push" })).toHaveCount(0);
    expect(await page.evaluate(() => (window as unknown as { __sent: unknown[] }).__sent.length)).toBe(0);
    await page.getByRole("button", { name: "Show new version" }).click();
    await page.getByRole("checkbox", { name: "I know 2 parts are hidden" }).check();
    const shown = await page.evaluate((sid) => (window as unknown as { __anyAgentsMock: { core: { world: { changeSets: Map<string, { headSha: string }> } } } }).__anyAgentsMock.core.world.changeSets.get(sid)!.headSha, SESSION);
    expect(shown).not.toBe(head);
    await page.getByRole("button", { name: "Approve and push" }).click();
    const unviewed = page.locator("m3e-dialog[open]");
    await unviewed.waitFor({ timeout: 2000 }).then(() => unviewed.getByRole("button", { name: "Approve and push" }).click(), () => undefined);
    await expect(page.getByText("Approved and pushed", { exact: true }).first()).toBeVisible();
    const sent = await page.evaluate(() => (window as unknown as { __sent: { headSha: string; acknowledgeHidden?: boolean }[] }).__sent);
    expect(sent).toHaveLength(1);
    expect(sent[0]).toMatchObject({ headSha: shown, acknowledgeHidden: true });
  });

  test("a force push says what it removes and needs its own tick for each change @main", async ({ page }) => {
    await openReview(page);
    const push = () => page.evaluate((sid) => (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.sim.addCommit(sid, "git", 0, 3), SESSION);
    await push();
    await page.getByRole("button", { name: "Show new version" }).click();
    await expect(page.getByRole("region", { name: "Commits removed" })).toContainText("removes 3 commits. 1 of them is not from this agent.");
    await expect(page.getByRole("region", { name: "Commits removed" }).getByRole("listitem").first()).toContainText(/^docs: how to roll back, Jan Example, .* ago, 3333333, not from this agent$/);
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeDisabled();
    await page.getByRole("checkbox", { name: "I know 3 commits will be removed" }).check();
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeEnabled();
    await push();
    await page.getByRole("button", { name: "Show new version" }).click();
    await expect(page.getByRole("checkbox", { name: "I know 3 commits will be removed" })).not.toBeChecked();
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeDisabled();
  });

  test("the not viewed question closes when new commits come @main", async ({ page }) => {
    await openReview(page);
    await markViewed(page, CI);
    await settled(page);
    await page.getByRole("button", { name: "Approve and push" }).click();
    const dialog = page.getByRole("dialog", { name: "5 files not viewed yet" });
    await expect(dialog).toBeVisible();
    await page.evaluate((sid) => (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.sim.addCommit(sid, "git"), SESSION);
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("button", { name: "Approve and push" })).toHaveCount(0);
  });

  test("decided elsewhere says by whom and removes the buttons", async ({ page }) => {
    await openReview(page);
    await page.evaluate((sid) => {
      const m = (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock;
      const cs = m.core.world.changeSets.get(sid)!;
      const actor = m.core.actor("mcp", "helper session");
      const next = { ...cs, state: "pushed", version: cs.version + 1, decidedBy: actor };
      m.core.world.changeSets.set(sid, next);
      m.core.emit({ type: "changeset.update", changeSet: next }, actor);
    }, SESSION);
    await expect(page.getByText(/Approved and pushed by helper session over MCP/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve and push" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /^Send back/ })).toHaveCount(0);
    await expect(page.getByRole("checkbox", { name: "Viewed" })).toHaveCount(0);
    await expect(file(page, REGISTRY).locator("table.diff")).toBeVisible();
  });

  test("lost connection turns deciding off and keeps what was typed @main", async ({ page }) => {
    await openReview(page);
    await firstChangedLine(page, REGISTRY).click();
    const form = page.getByRole("form", { name: /^Comment on/ });
    await form.getByRole("textbox", { name: "Comment" }).fill("Typed before the connection dropped");
    await page.evaluate(() => (window as unknown as { __anyAgentsMock: MockHandle }).__anyAgentsMock.setOffline(true));
    await expect(page.getByText(/No connection/).first()).toBeVisible();
    await expect(form.getByRole("textbox", { name: "Comment" })).toHaveValue("Typed before the connection dropped");
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeDisabled({ timeout: 10_000 });
  });

  test("keyboard only: view every file with v and approve", async ({ page, browserName }) => {
    test.skip(browserName === "webkit", "Safari tabbing order differs; keyboard is covered in Chromium");
    await openReview(page);
    // Nothing is focused yet: the shortcuts still work.
    await page.keyboard.press("?");
    const keys = page.getByRole("dialog", { name: "Keyboard shortcuts" });
    await expect(keys).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(keys).toBeHidden();
    // The person is known once the decision buttons are on; until then the page does not let anyone mark files.
    await expect(page.getByRole("button", { name: "Approve and push" })).toBeEnabled();
    // Focus is inside the review (the heading, put there on arrival).
    await page.getByRole("heading", { level: 1, name: "Review changes" }).focus();
    for (let i = 0; i < 6; i++) {
      await page.keyboard.press("v");
      await expect(await progress(page)).toHaveText(`${i + 1} of 6 viewed`);
      await settled(page);
    }
    // Tab until the filled button has focus; the bar is the last stop in the review.
    const approve = page.getByRole("button", { name: "Approve and push" });
    for (let i = 0; i < 80 && !(await approve.evaluate((el) => el === document.activeElement || el.matches(":focus-within"))); i++) {
      await page.keyboard.press("Tab");
    }
    await expect(approve).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.getByText("Approved and pushed", { exact: true }).first()).toBeVisible();
  });

  test("j and k move between files and c comments on the focused file", async ({ page }) => {
    await openReview(page);
    await page.getByRole("heading", { level: 1, name: "Review changes" }).focus();
    await page.keyboard.press("j");
    await settled(page);
    await expect(file(page, LEGACY).locator(".diff-file__path")).toBeFocused();
    await page.keyboard.press("k");
    await expect(file(page, CI).locator(".diff-file__path")).toBeFocused();
    await page.keyboard.press("c");
    await expect(page.getByRole("form", { name: /^Comment on/ })).toBeVisible();
    await expect(page.getByRole("textbox", { name: "Comment" })).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("form", { name: /^Comment on/ })).toHaveCount(0);
    // Focus returns to the line number it came from.
    await expect(page.locator(".diff-lineno--button:focus")).toHaveCount(1);
  });

  test("line numbers say what kind of line they are", async ({ page }) => {
    await openReview(page);
    await expect(file(page, REGISTRY).getByRole("button", { name: "Comment on added line 83" })).toBeVisible();
    await expect(file(page, REGISTRY).getByRole("button", { name: "Comment on removed line 77" })).toBeVisible();
    await expect(file(page, REGISTRY).getByRole("button", { name: "Comment on unchanged line 78" })).toBeVisible();
    await expect(page.getByRole("region", { name: /registry.yaml/ }).first()).toBeVisible();
  });
});
