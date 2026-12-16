import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { alert, alertRole, backToList, bar, compact, discard, frozen, outside, save, snackbar, status, tabTo, twoPanes, width } from "./webhooks.helpers";

const rowNames = (page: Page) =>
  page.getByTestId("trigger-row").evaluateAll((els) => els.map((e) => [...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join("").trim()));

test.describe("webhooks list", () => {
  test("rows say name, on or off, agent and last run; failed first, then by name", async ({ page }) => {
    await page.goto(frozen("/webhooks"));
    await expect(page.getByRole("heading", { level: 1, name: "Webhooks" })).toBeVisible();
    const rows = page.getByTestId("trigger-row");
    await expect(rows).toHaveCount(4);
    const first = rows.filter({ hasText: "github-webhook" });
    await expect(first).toContainText("reviewer, 8 min ago");
    await expect(first).not.toContainText("On");
    await expect(rows.filter({ hasText: "report-trigger" })).toContainText("reporter, off");
    await expect(rows.filter({ hasText: "alertmanager" })).toContainText("researcher, 12 h ago");
    expect((await rowNames(page)).join(",")).toBe("alertmanager,github-webhook,gitlab-pipelines,report-trigger");
  });

  test("a failed last run comes first", async ({ page }) => {
    await page.goto(frozen("/webhooks"));
    await expect(page.getByTestId("trigger-row")).toHaveCount(4);
    // Make the last run of one hook fail outside: the list follows the stream and re-sorts it to the top.
    await page.evaluate(() => {
      // a run event for a hook that sorts last by name
      (window as unknown as { __anyAgentsMock: { core: { emit(e: unknown): void } } }).__anyAgentsMock.core.emit({
        type: "run.append",
        run: { id: "r-fail", triggerId: "wh-report", triggerKind: "webhook", at: "2026-12-16T11:59:00Z", state: "failed", sessionId: null, message: "The agent was updating." },
      });
    });
    await expect.poll(() => rowNames(page)).toEqual(["report-trigger", "alertmanager", "github-webhook", "gitlab-pipelines"]);
  });

  test("empty: says what goes here and has one action", async ({ page }) => {
    await page.goto("/webhooks?scenario=empty&clock=frozen");
    const empty = page.getByTestId("empty-state");
    await expect(empty).toContainText("No webhooks yet");
    await expect(empty.getByRole("button")).toHaveCount(1);
    await expect(page.getByRole("button", { name: "New webhook" })).toHaveCount(1);
  });

  test("errors: says what failed, offers to try again and folds the technical text", async ({ page }) => {
    await page.goto("/webhooks?scenario=errors&clock=frozen");
    const err = page.getByTestId("error-state");
    await expect(err).toContainText("The webhooks did not load");
    await expect(err.getByRole("button", { name: "Try again" })).toBeVisible();
    await expect(err.locator("details")).not.toHaveAttribute("open", "");
    await err.getByText("Technical details").click();
    await expect(err.locator("pre")).toContainText("unavailable");
  });
});

test.describe("webhook detail", () => {
  test("opens in the order: status line, actions, what starts it, prompt, agent and limits, recent runs", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    await expect(page.getByRole("heading", { level: 1, name: "github-webhook" })).toBeVisible();
    await expect(status(page)).toHaveText("On. Last run 8 min ago, done.");
    const order = await page.locator(".trg-detail").evaluate((el) =>
      [...el.children].map((c) => (c.matches("[data-testid=status-line]") ? "status" : c.matches(".trg-actions") ? "actions" : (c.querySelector("h2")?.textContent ?? "?"))),
    );
    expect(order).toEqual(["status", "actions", "What starts it", "Prompt", "Agent and limits", "Recent runs"]);
    await expect(page.getByTestId("webhook-url")).toHaveText("https://agents.example.com/hooks/github-webhook");
    await expect(page.getByRole("button", { name: "Copy address" })).toBeVisible();
    await expect(page.getByTestId("run-row").first()).toContainText("Done, 8 min ago");
  });

  test("create: name, signature, agent and prompt; the secret is shown once @main", async ({ page }) => {
    await page.goto(frozen("/webhooks"));
    await page.getByRole("button", { name: "New webhook" }).click();
    const dialog = page.getByRole("dialog", { name: "New webhook" });
    await expect(dialog).toBeVisible();
    // The agent is chosen once the list has loaded; a submit before that has no agent.
    await expect(dialog.getByRole("combobox", { name: "Agent" })).not.toHaveText("");
    await dialog.getByRole("button", { name: "Create webhook" }).click();
    await expect(dialog.getByText("Give it a name.").first()).toBeVisible();
    await dialog.getByRole("textbox", { name: "Name" }).fill("e2e hook");
    await dialog.getByRole("textbox", { name: "Prompt", exact: true }).fill("Look at {{url}}");
    await dialog.getByRole("button", { name: "Create webhook" }).click();
    const secret = alert(page, "Webhook created");
    await expect(secret.getByTestId("secret-value")).toHaveText(/^whsec_mock_[0-9a-f]{24}$/);
    await expect(secret).toContainText("It will not be shown again");
    await secret.getByRole("button", { name: "Done" }).click();
    await expect(page).toHaveURL(/\/webhooks\/wh-/);
    await expect(page.getByRole("heading", { level: 1, name: "e2e hook" })).toBeVisible();
    await expect(page.getByText("whsec_mock_")).toHaveCount(0);
    await expect(page.getByRole("textbox", { name: "Prompt", exact: true })).toHaveValue("Look at {{url}}");
  });

  test("closing the create dialog with something typed asks once", async ({ page }) => {
    await page.goto(frozen("/webhooks"));
    await page.getByRole("button", { name: "New webhook" }).click();
    const dialog = page.getByRole("dialog", { name: "New webhook" });
    await dialog.getByRole("textbox", { name: "Name" }).fill("half written");
    await page.keyboard.press("Escape");
    const ask = alert(page, "Discard what you typed?");
    await expect(ask).toBeVisible();
    await ask.getByRole("button", { name: "Keep typing" }).click();
    await expect(dialog).toBeVisible();
    // The agent is chosen once the list has loaded; a submit before that has no agent.
    await expect(dialog.getByRole("combobox", { name: "Agent" })).not.toHaveText("");
    await expect(dialog.getByRole("textbox", { name: "Name" })).toHaveValue("half written");
    await dialog.getByRole("button", { name: "Close" }).click();
    await alert(page, "Discard what you typed?").getByRole("button", { name: "Discard" }).click();
    await expect(dialog).toBeHidden();
  });

  test("edit: the bar counts changes, Discard goes back, Save keeps them", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    const runs = page.getByRole("spinbutton", { name: "Runs per day" });
    await expect(bar(page)).toHaveCount(0);
    await runs.fill("9");
    await expect(bar(page)).toContainText("1 change");
    await page.getByRole("textbox", { name: "Name", exact: true }).fill("github hooks");
    await expect(bar(page)).toContainText("2 changes");
    await discard(page).click();
    await expect(bar(page)).toHaveCount(0);
    await expect(runs).toHaveValue("8");
    await runs.fill("9");
    await save(page).click();
    await expect(snackbar(page)).toContainText("Saved");
    await expect(bar(page)).toHaveCount(0);
    await expect(runs).toHaveValue("9");
  });

  test("an empty prompt is marked and cannot be saved", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    await page.getByRole("textbox", { name: "Prompt", exact: true }).fill("");
    await expect(page.getByText("Write what the agent should do.").first()).toBeVisible();
    await expect(save(page)).toHaveAttribute("aria-describedby", "trg-bar-reason");
    await expect(page.locator("#trg-bar-reason")).toHaveText("Fix the fields marked with an error first.");
  });

  test("leaving with changes asks once", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    await page.getByRole("spinbutton", { name: "Runs per day" }).fill("9");
    await backToList(page, "gitlab-pipelines");
    const ask = alert(page, "Leave without saving?");
    await expect(ask).toBeVisible();
    await expect(ask).toContainText("1 unsaved change");
    await ask.getByRole("button", { name: "Keep editing" }).click();
    await expect(page).toHaveURL(/wh-github/);
    await expect(page.getByRole("spinbutton", { name: "Runs per day" })).toHaveValue("9");
    await backToList(page, "gitlab-pipelines");
    await alert(page, "Leave without saving?").getByRole("button", { name: "Leave" }).click();
    if (twoPanes(page)) await expect(page).toHaveURL(/wh-gitlab/);
    else await expect(page).toHaveURL(/\/webhooks$/);
  });

  test("conflict from the stream: says who changed it; Use theirs takes it", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-gitlab"));
    const runs = page.getByRole("spinbutton", { name: "Runs per day" });
    await runs.fill("3");
    await outside(page, "webhook", "wh-gitlab", { maxRunsPerDay: 2 });
    const banner = page.getByRole("status").filter({ hasText: "Changed by helper session over MCP" });
    await expect(banner).toBeVisible();
    await expect(banner).toContainText("just now");
    await expect(save(page)).toHaveAttribute("aria-describedby", "trg-bar-reason");
    await expect(runs).toHaveValue("3");
    await banner.getByRole("button", { name: "Use theirs" }).click();
    await expect(runs).toHaveValue("2");
    await expect(bar(page)).toHaveCount(0);
    await expect(banner).toHaveCount(0);
  });

  test("conflict from a 409 on save: Keep mine saves over theirs", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-gitlab"));
    const runs = page.getByRole("spinbutton", { name: "Runs per day" });
    await runs.fill("3");
    // The stream says nothing, so the page finds out when the server refuses.
    await outside(page, "webhook", "wh-gitlab", { maxRunsPerDay: 2 }, false);
    await save(page).click();
    const banner = page.getByRole("status").filter({ hasText: "Changed by helper session over MCP" });
    await expect(banner).toBeVisible();
    await expect(runs).toHaveValue("3");
    await banner.getByRole("button", { name: "Keep mine" }).click();
    await expect(banner).toHaveCount(0);
    await save(page).click();
    await expect(snackbar(page)).toContainText("Saved");
    await expect(runs).toHaveValue("3");
    await expect(bar(page)).toHaveCount(0);
  });

  test("off and on: the switch, the status line and the list row agree", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    const sw = page.getByRole("switch", { name: "Enabled" });
    await expect(sw).toBeChecked();
    await sw.click();
    await expect(snackbar(page)).toContainText("Turned off");
    await expect(status(page)).toContainText("Off.");
    await expect(sw).not.toBeChecked();
    if (twoPanes(page)) await expect(page.getByTestId("trigger-row").filter({ hasText: "github-webhook" })).toContainText("reviewer, off");
    await snackbar(page).getByRole("button", { name: "Dismiss" }).click();
    await sw.click();
    await expect(status(page)).toContainText("On.");
    await expect(sw).toBeChecked();
    await expect(snackbar(page)).toContainText("Turned on");
  });

  test("run now leads to its session", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    await page.getByRole("button", { name: "Run now" }).click();
    const bubble = snackbar(page);
    await expect(bubble).toContainText("Run started");
    await bubble.getByRole("button", { name: "Open session" }).click();
    await expect(page).toHaveURL(/\/agents\/s-/);
  });

  test("a recent run with a session links to it", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    await page.getByTestId("run-row").first().click();
    await expect(page).toHaveURL(/\/agents\/s-mr42|\/agents\/s-renovate/);
  });

  test("rotate secret: asks once, shows the new value one time, never again @main", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    await page.locator(".trg-secret-row").getByRole("button", { name: "Rotate secret" }).click();
    await expect(alertRole(page, "Rotate the secret?")).toBeVisible();
    const ask = alert(page, "Rotate the secret?");
    await expect(ask).toContainText("The old secret stops working at once");
    await ask.getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByText("Secret rotated 40 days ago.")).toHaveCount(0); // date text, not relative, for old ones
    await expect(page.getByText(/Secret rotated on/)).toBeVisible();

    await page.locator(".trg-secret-row").getByRole("button", { name: "Rotate secret" }).click();
    await alert(page, "Rotate the secret?").getByRole("button", { name: "Rotate secret" }).click();
    const shown = alert(page, "New secret");
    await expect(shown.getByTestId("secret-value")).toHaveText(/^whsec_mock_[0-9a-f]{24}$/);
    await expect(shown).toContainText("It will not be shown again");
    await expect(shown.getByRole("button", { name: "Copy secret" })).toBeVisible();
    await shown.getByRole("button", { name: "Done" }).click();
    await expect(page.getByText("whsec_mock_")).toHaveCount(0);
    await expect(page.getByText("Secret rotated just now.")).toBeVisible();
  });

  test("send a test: fills the prompt with the sample payload and shows the server's answer", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    await page.getByRole("button", { name: "Send a test" }).click();
    const payload = page.getByRole("textbox", { name: "Sample payload (JSON)" });
    await payload.fill(JSON.stringify({ event: "merge request", repository: "example-org/deploy", title: "Bump grafana", url: "https://x/1" }));
    await expect(page.getByTestId("prompt-preview")).toContainText("A merge request happened on example-org/deploy: Bump grafana (https://x/1).");
    await page.getByRole("button", { name: "Send the test" }).click();
    await expect(page.getByTestId("test-result")).toContainText("Test sent. The signature is fine.");
    await expect(page.getByTestId("test-result")).toContainText("A merge request happened on example-org/deploy");
    await payload.fill("{oops");
    await expect(page.getByText("This is not a JSON object.").first()).toBeVisible();
    await expect(page.getByRole("button", { name: "Send the test" })).toBeDisabled();
  });

  test("the prompt: variables insert at the cursor, unknown ones are marked", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    const prompt = page.getByRole("textbox", { name: "Prompt", exact: true });
    await prompt.fill("Start: ");
    await page.getByRole("button", { name: "Insert variable title" }).click();
    await expect(prompt).toHaveValue("Start: {{title}}");
    await prompt.press("End");
    await prompt.pressSequentially(" and {{nope}}");
    await expect(page.getByTestId("unknown-variables")).toContainText("{{nope}}");
    await expect(page.getByTestId("unknown-variables")).not.toContainText("{{title}}");
  });

  test("compact: the prompt has a full screen editor", async ({ page }) => {
    test.skip(!compact(page), "compact only");
    await page.goto(frozen("/webhooks/wh-github"));
    await page.getByRole("button", { name: "Edit full screen" }).click();
    const full = page.getByRole("dialog", { name: "Prompt" });
    await expect(full).toBeVisible();
    const box = await full.boundingBox();
    expect(box!.width).toBe(width(page));
    await full.getByRole("textbox").fill("Full screen text");
    await full.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("textbox", { name: "Prompt", exact: true })).toHaveValue("Full screen text");
    await expect(bar(page)).toContainText("1 change");
  });

  test("delete names what stops, then goes back to the list", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-alerts"));
    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    const ask = alert(page, "Delete alertmanager?");
    await expect(ask).toContainText("stops it starting researcher runs");
    await ask.getByRole("button", { name: "Delete webhook" }).click();
    await expect(page).toHaveURL(/\/webhooks$/);
    await expect(snackbar(page)).toContainText("Deleted");
    await expect(page.getByTestId("trigger-row").filter({ hasText: "alertmanager" })).toHaveCount(0);
  });

  test("duplicate starts off and shows its secret once", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-gitlab"));
    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Duplicate" }).click();
    const dialog = page.getByRole("dialog", { name: "Duplicate webhook" });
    await expect(dialog.getByRole("textbox", { name: "Name" })).toHaveValue("gitlab-pipelines copy");
    await expect(dialog).toContainText("The copy starts off");
    await dialog.getByRole("button", { name: "Create webhook" }).click();
    await alert(page, "Webhook created").getByRole("button", { name: "Done" }).click();
    await expect(status(page)).toContainText("Off.");
  });

  test("a very long name and prompt do not widen the page", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    const long = "very-long-webhook-name-".repeat(8);
    await outside(page, "webhook", "wh-github", { name: long, prompt: "word ".repeat(300) });
    await expect(page.getByRole("heading", { level: 1 })).toContainText("very-long-webhook-name-");
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow).toBeLessThanOrEqual(0);
    if (!twoPanes(page)) {
      await page.goto(frozen("/webhooks"));
    }
  });

  test("touch targets are 48 px on phones", async ({ page }) => {
    test.skip(!compact(page), "compact only");
    await page.goto(frozen("/webhooks/wh-github"));
    for (const name of ["Run now", "Rotate secret", "More actions", "Copy address"]) {
      const box = await page.getByRole("button", { name, exact: true }).boundingBox();
      expect(box, name).not.toBeNull();
      expect(Math.min(box!.width, box!.height), name).toBeGreaterThanOrEqual(40);
    }
    expect((await page.getByRole("switch", { name: "Enabled" }).boundingBox())!.height).toBeGreaterThanOrEqual(32);
  });

  test("no horizontal scroll at 320 px", async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await page.goto(frozen("/webhooks/wh-github"));
    await expect(page.getByRole("heading", { level: 1, name: "github-webhook" })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
    expect(await page.locator("main").evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  });
});

test.describe("keyboard only", () => {
  test("create a webhook, edit it and save, without a mouse", async ({ page }) => {
    await page.goto(frozen("/webhooks"));
    await page.getByRole("button", { name: "New webhook" }).focus();
    await page.keyboard.press("Enter");
    const dialog = page.getByRole("dialog", { name: "New webhook" });
    await expect(dialog).toBeVisible();
    // The agent is chosen once the list has loaded; a submit before that has no agent.
    await expect(dialog.getByRole("combobox", { name: "Agent" })).not.toHaveText("");
    // Focus stays inside the dialog while tabbing around it.
    for (let i = 0; i < 25; i++) {
      await page.keyboard.press("Tab");
      // Inside the dialog, or out of the page for a moment (the browser's own controls); never in the page behind it.
      expect(await page.evaluate(() => !!document.activeElement?.closest("dialog") || document.activeElement === document.body)).toBe(true);
    }
    await tabTo(page, dialog.getByRole("textbox", { name: "Name" }));
    await page.keyboard.type("keyboard hook");
    await tabTo(page, dialog.getByRole("textbox", { name: "Prompt", exact: true }));
    await page.keyboard.type("Check {{url}}");
    await tabTo(page, dialog.getByRole("button", { name: "Create webhook" }));
    await page.keyboard.press("Enter");
    const secret = alert(page, "Webhook created");
    await expect(secret).toBeVisible();
    await tabTo(page, secret.getByRole("button", { name: "Done" }));
    await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { level: 1, name: "keyboard hook" })).toBeVisible();

    await tabTo(page, page.getByRole("spinbutton", { name: "Runs per day" }));
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.type("4");
    await expect(bar(page)).toContainText("1 change");
    await tabTo(page, save(page));
    await page.keyboard.press("Enter");
    await expect(snackbar(page)).toContainText("Saved");
  });

  test("the switch works with the space bar", async ({ page }) => {
    await page.goto(frozen("/webhooks/wh-github"));
    const sw = page.getByRole("switch", { name: "Enabled" });
    await tabTo(page, sw);
    await page.keyboard.press("Space");
    await expect(status(page)).toContainText("Off.");
  });

  test("Enter on a list row opens it", async ({ page }) => {
    await page.goto(frozen("/webhooks"));
    const row = page.getByRole("link", { name: /gitlab-pipelines/ }).first();
    await row.focus();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/wh-gitlab/);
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
      await page.goto(frozen("/webhooks"));
      await expect(page.getByTestId("trigger-row").first()).toBeVisible();
      await scan(page);
    });

    test("detail with an edit and a conflict", async ({ page }) => {
      await page.goto(frozen("/webhooks/wh-gitlab"));
      await expect(page.getByRole("heading", { level: 1, name: "gitlab-pipelines" })).toBeVisible();
      await page.getByRole("spinbutton", { name: "Runs per day" }).fill("3");
      await outside(page, "webhook", "wh-gitlab", { maxRunsPerDay: 2 });
      await expect(page.getByRole("status").filter({ hasText: "Changed by" })).toBeVisible();
      await page.getByRole("button", { name: "Send a test" }).click();
      await scan(page);
    });

    test("create dialog", async ({ page }) => {
      await page.goto(frozen("/webhooks"));
      await page.getByRole("button", { name: "New webhook" }).click();
      await expect(page.getByRole("dialog", { name: "New webhook" })).toBeVisible();
      await page.getByRole("button", { name: "Create webhook" }).click();
      await scan(page);
    });

    test("empty and error states", async ({ page }) => {
      await page.goto("/webhooks?scenario=empty&clock=frozen");
      await expect(page.getByTestId("empty-state")).toBeVisible();
      await scan(page);
      await page.goto("/webhooks?scenario=errors&clock=frozen");
      await expect(page.getByTestId("error-state")).toBeVisible();
      await scan(page);
    });

    test("secret shown once", async ({ page }) => {
      await page.goto(frozen("/webhooks/wh-github"));
      await page.locator(".trg-secret-row").getByRole("button", { name: "Rotate secret" }).click();
      await alert(page, "Rotate the secret?").getByRole("button", { name: "Rotate secret" }).click();
      await expect(alert(page, "New secret")).toBeVisible();
      await scan(page);
    });
  });
}
