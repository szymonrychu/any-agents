import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { inLane } from "./webhooks.helpers";

const Q = "?clock=frozen";

/** The CodeMirror line that holds some text. */
const kinds = (page: Page) => page.getByRole("navigation", { name: "Kinds of settings" });

const cmLine = (page: Page, text: string) => page.locator(".cm-line", { hasText: text }).first();

async function outside(page: Page, kind: string, name: string, from: string, to: string, who = "helper session") {
  await page.evaluate(
    ([k, n, a, b, w]) => {
      const mock = (window as unknown as { __anyAgentsMock: { editConfigOutside(k: string, n: string, f: (y: string) => string, w: string): void } }).__anyAgentsMock;
      mock.editConfigOutside(k!, n!, (y) => y.replace(a!, b!), w!);
    },
    [kind, name, from, to, who],
  );
}

/** Leaves the editor: the rail link on wide windows, the menu modal on narrow ones. */
async function leave(page: Page) {
  const wide = (page.viewportSize()?.width ?? 0) >= 600;
  if (wide) {
    const show = page.getByRole("button", { name: "Show Navigation" });
    if (await show.count()) await show.click();
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Webhooks" }).click();
  }
  else {
    const link = page.getByRole("dialog", { name: "Navigation" }).getByRole("link", { name: "Webhooks" });
    await (await inLane(page, link)).click();
  }
}

test.describe("settings frame", () => {
  test("lists the kinds in order and the objects of a kind", async ({ page }) => {
    await page.goto(`/settings${Q}`);
    await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible();
    await expect(page.getByText("Chats the agents answer in")).toHaveCount(0);
    await expect(page.getByText("What runs your work")).toHaveCount(0);
    await expect(page.getByRole("link", { name: /^Model configs/ })).toBeVisible();
    const text = await kinds(page).innerText();
    expect(text).not.toContain("When a message tells you");
    const order = ["Alerts", "Chats and requests", "Queue", "Activity", "Appearance", "Agents", "Agent templates", "Model configs", "MCP servers", "Egress policies", "Harnesses", "Matrix rooms"].map((n) => text.indexOf(n));
    expect(order.every((i) => i >= 0)).toBe(true);
    expect([...order].sort((x, y) => x - y)).toEqual(order);
    await page.getByRole("link", { name: /^Model configs/ }).click();
    await expect(page.getByRole("link", { name: /llama-local/ })).toBeVisible();
    await page.goto(`/settings/agents${Q}`);
    await expect(page.getByRole("link", { name: /^implementor/ }).first()).toBeVisible();
  });
});

test.describe("queue and activity under settings", () => {
  test("Queue and Activity open as subspaces of Settings", async ({ page }) => {
    const wide = (page.viewportSize()?.width ?? 0) >= 840;
    await page.goto(`/settings${Q}`);
    await kinds(page).getByRole("link", { name: /^Queue/ }).click();
    await expect(page).toHaveURL(/\/settings\/queue/);
    await expect(page.getByRole("region", { name: "Limits" })).toBeVisible();
    if (wide) await expect(kinds(page).getByRole("link", { name: /^Activity/ })).toBeVisible();
    await page.goto(`/settings${Q}`);
    await kinds(page).getByRole("link", { name: /^Activity/ }).click();
    await expect(page).toHaveURL(/\/settings\/activity/);
    await expect(page.getByRole("heading", { level: 1, name: "Activity" })).toBeVisible();
  });
});

test.describe("nested rails", () => {
  test.describe("desktop", () => {
    test.use({ viewport: { width: 1440, height: 900 } });

    const lane = (page: Page, name: string) => page.getByRole("navigation", { name, exact: true });

    test("an open kind shows only its objects, the hamburger shows every lane with the path selected", async ({ page }) => {
      await page.goto(`/settings/modelconfigs${Q}`);
      await expect(lane(page, "Model configs")).toBeVisible();
      await expect(page.getByText("Pick a kind to see its objects.")).toBeVisible();
      await expect(kinds(page)).toBeHidden();
      await expect(lane(page, "Main")).toBeHidden();
      await lane(page, "Model configs").getByRole("link", { name: /llama-local/ }).click();
      await expect(page).toHaveURL(/\/settings\/modelconfigs\/.+\/llama-local/);
      await page.getByRole("button", { name: "Show Navigation" }).click();
      await expect(lane(page, "Main").getByRole("link", { name: "Settings" })).toHaveAttribute("aria-current", "page");
      await expect(kinds(page).getByRole("link", { name: "Model configs" })).toHaveAttribute("aria-current", "page");
      await expect(lane(page, "Model configs").getByRole("link", { name: /llama-local/ })).toHaveAttribute("aria-current", "page");
    });

    test("an object tile shows its whole name, and the New tile opens the create dialog", async ({ page }) => {
      const long = "a-model-config-with-a-very-long-name-to-wrap";
      await page.goto(`/settings/modelconfigs${Q}`);
      await lane(page, "Model configs").getByRole("button", { name: "New model config" }).click();
      await expect(page.getByRole("dialog", { name: "New model config" })).toBeVisible();
      await page.getByRole("textbox", { name: "Name" }).fill(long);
      await page.getByRole("button", { name: "Continue" }).click();
      await page.getByRole("textbox", { name: /^Model/ }).fill("m-1");
      await page.getByRole("button", { name: "Review and create" }).click();
      await page.getByRole("button", { name: /^Create$/ }).click();
      const tile = lane(page, "Model configs").getByRole("link", { name: long });
      await expect(tile).toBeVisible();
      const [laneBox, tileBox, textBox] = await Promise.all([
        lane(page, "Model configs").boundingBox(),
        tile.boundingBox(),
        tile.locator(".rail-tile__pill").boundingBox(),
      ]);
      expect(textBox!.x).toBeGreaterThanOrEqual(laneBox!.x);
      expect(textBox!.x + textBox!.width).toBeLessThanOrEqual(laneBox!.x + laneBox!.width);
      expect(textBox!.height).toBeLessThanOrEqual(tileBox!.height);
      expect(tileBox!.height % 76).toBe(0);
      expect(tileBox!.height).toBeGreaterThan(76);
    });

    test("secrets open by name in the detail, not in a lane", async ({ page }) => {
      await page.goto(`/settings/secrets${Q}`);
      const detail = page.getByRole("region", { name: "Details" });
      await expect(detail.getByRole("textbox", { name: "Name", exact: true })).toBeVisible();
      await expect(detail.getByRole("button", { name: "Open" })).toBeVisible();
      await expect(page.getByRole("navigation", { name: "Secrets" })).toHaveCount(0);
    });

    test("creating an agent keeps the objects lane beside the new object", async ({ page }) => {
      await page.goto(`/settings/agents${Q}`);
      await page.getByRole("button", { name: "New agent" }).click();
      await page.getByRole("textbox", { name: "Name" }).fill("fresh-agent");
      await page.getByRole("button", { name: "Continue" }).click();
      await expect(page).toHaveURL(/_new/);
      await expect(lane(page, "Agents")).toBeVisible();
    });
  });

  test.describe("phone", () => {
    test.use({ viewport: { width: 390, height: 844 } });

    test("the detail fills the page and the app bar menu opens every lane in a modal", async ({ page }) => {
      await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
      await expect(page.getByRole("region", { name: "Details" })).toBeVisible();
      await expect(kinds(page)).toHaveCount(0);
      await page.getByRole("button", { name: "Open navigation" }).click();
      const modal = page.getByRole("dialog", { name: "Navigation" });
      await expect(modal).toBeVisible();
      await expect(modal.getByRole("navigation", { name: "Main", exact: true }).getByRole("link", { name: "Settings" })).toHaveAttribute("aria-current", "page");
      await expect(modal.getByRole("link", { name: "Model configs" })).toHaveAttribute("aria-current", "page");
      await expect(modal.getByRole("navigation", { name: "Model configs", exact: true }).getByRole("link", { name: /llama-local/ })).toHaveAttribute("aria-current", "page");
      await modal.getByRole("link", { name: "Alerts" }).click();
      await expect(page).toHaveURL(/\/settings\/alerts/);
      await expect(modal).toBeHidden();
    });
  });
});

test("a focused form field draws one ring, not two", async ({ page }) => {
  await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
  const model = page.getByRole("textbox", { name: /^Model/ });
  await expect(model).toHaveValue("llm");
  await page.keyboard.press("Tab");
  await model.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await expect(model).toBeFocused();
  expect(await model.evaluate((el) => getComputedStyle(el).outlineStyle)).toBe("none");
});

test.describe("settings editor", () => {
  test("form edit shows in YAML, YAML edit shows in the form, review, save @main", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
    const model = page.getByRole("textbox", { name: /^Model/ });
    await expect(model).toHaveValue("llm");
    await model.fill("llm-two");
    await model.blur();
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toContainText("1 change");

    await page.getByRole("tab", { name: "YAML" }).click();
    await expect(cmLine(page, "model: llm-two")).toBeVisible();
    await cmLine(page, "maxTokens").click();
    await page.keyboard.press("End");
    await page.keyboard.press("Backspace");
    await page.keyboard.press("Backspace");
    await page.keyboard.press("Backspace");
    await page.keyboard.press("Backspace");
    await page.keyboard.type("4096");
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toContainText("2 changes");

    await page.getByRole("tab", { name: "Form" }).click();
    await expect(page.getByRole("textbox", { name: /Max tokens/i })).toHaveValue("4096");

    await page.getByRole("button", { name: "Review and save" }).click();
    await expect(page.locator(".object-review")).toContainText("model: llm-two");
    const save = page.getByRole("button", { name: /^Save$/ });
    await expect(save).toBeEnabled();
    await save.click();
    await expect(page.getByText("Saved", { exact: true }).first()).toBeVisible();
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toHaveCount(0);
    await expect(page.getByRole("textbox", { name: /^Model/ })).toHaveValue("llm-two");
  });

  test("a template shows Skills and Plugins in the main section and Annotations behind more fields", async ({ page }) => {
    await page.goto(`/settings/agenttemplates/kagent/coder${Q}`);
    await expect(page.getByRole("group", { name: "Skills" })).toBeVisible();
    await expect(page.getByRole("group", { name: "Plugins" })).toBeVisible();
    await expect(page.getByRole("group", { name: "Annotations" })).toHaveCount(0);
    await page.getByRole("button", { name: /More fields/ }).last().click();
    await expect(page.getByRole("heading", { name: "Annotations" })).toBeVisible();
  });

  test("a template skills picker writes an imported skill and shows a native one disabled", async ({ page }) => {
    await page.goto(`/settings/agenttemplates/kagent/coder${Q}`);
    await page.getByRole("combobox", { name: "Add a skill" }).click();
    await expect(page.getByRole("option", { name: /triage-alert/ })).toHaveAttribute("aria-disabled", "true");
    await page.getByRole("option", { name: "bump-chart" }).click();
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toContainText("1 change");
  });

  test("a change made over MCP while saving asks which version to keep", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
    const model = page.getByRole("textbox", { name: /^Model/ });
    await model.fill("mine");
    await model.blur();
    await outside(page, "ModelConfig", "llama-local", "maxTokens: 2048", "maxTokens: 1024");
    await expect(page.getByText(/Changed over MCP/)).toBeVisible();
    await page.getByRole("button", { name: "Review and save" }).click();
    await expect(page.getByRole("region", { name: "Their version" })).toBeVisible();
    await expect(page.getByRole("region", { name: "Your version" })).toBeVisible();
    await page.getByRole("button", { name: "Keep mine on top" }).click();
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toContainText("1 change");
    await page.getByRole("tab", { name: "YAML" }).click();
    await expect(cmLine(page, "model: mine")).toBeVisible();
    await expect(cmLine(page, "maxTokens: 1024")).toBeVisible();
    await page.getByRole("button", { name: "Review and save" }).click();
    await page.getByRole("button", { name: /^Save$/ }).click();
    await expect(page.getByText("Saved", { exact: true }).first()).toBeVisible();
  });

  test("use theirs drops my edit and takes the other version", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
    const model = page.getByRole("textbox", { name: /^Model/ });
    await model.fill("mine");
    await model.blur();
    await outside(page, "ModelConfig", "llama-local", "model: llm", "model: theirs");
    await page.getByRole("button", { name: "Review and save" }).click();
    await page.getByRole("button", { name: "Use theirs" }).click();
    await expect(page.getByRole("textbox", { name: /^Model/ })).toHaveValue("theirs");
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toHaveCount(0);
  });

  test("an outside change with no local edits updates in place", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
    await expect(page.getByRole("textbox", { name: /^Model/ })).toHaveValue("llm");
    await outside(page, "ModelConfig", "llama-local", "model: llm", "model: elsewhere");
    await expect(page.getByRole("textbox", { name: /^Model/ })).toHaveValue("elsewhere");
    await expect(page.getByText(/Changed over MCP/)).toBeVisible();
  });

  test("an object managed from git is read only and can be copied", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/claude-opus-5-5${Q}`);
    await expect(page.getByText(/managed from git/i).first()).toBeVisible();
    await expect(page.getByRole("textbox")).toHaveCount(0);
    await expect(page.getByText("claude-opus-5-5", { exact: true }).last()).toBeVisible();
    await expect(page.getByText(/Not set \(\d+\)/)).toBeVisible();
    await expect(page.getByRole("button", { name: /Review and save/ })).toHaveCount(0);
    await page.getByRole("button", { name: /Copy as new/ }).first().click();
    await expect(page).toHaveURL(/_new/);
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toBeVisible();
  });

  test("a field the schema does not know is listed and kept @main", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/claude-fable-5-2${Q}`);
    await expect(page.getByText(/Not in this form/)).toBeVisible();
    await page.getByRole("button", { name: /Show in YAML/ }).first().click();
    await expect(cmLine(page, "fallbackModel")).toBeVisible();
    const before = await page.locator(".cm-content").innerText();
    await page.getByRole("tab", { name: "Form" }).click();
    await page.getByRole("textbox", { name: /^Model/ }).fill("claude-fable-5-3");
    await page.getByRole("tab", { name: "YAML" }).click();
    const after = await page.locator(".cm-content").innerText();
    expect(after).toContain("fallbackModel");
    expect(after.replace("claude-fable-5-3", "claude-fable-5-2").replace(/\s+/g, " ")).toBe(before.replace(/\s+/g, " "));
  });

  test("broken YAML says where and why and blocks the save", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
    await page.getByRole("tab", { name: "YAML" }).click();
    await cmLine(page, "provider").click();
    await page.keyboard.press("End");
    await page.keyboard.type(": : [");
    await expect(page.getByRole("region", { name: "Problems" })).toBeVisible();
    await expect(page.getByText("Fix the YAML first.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Review and save" })).toBeDisabled();
    await page.getByRole("tab", { name: "Form" }).click();
    await expect(page.getByText(/line \d+/i).first()).toBeVisible();
  });

  test("leaving with changes asks once", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
    const model = page.getByRole("textbox", { name: /^Model/ });
    await model.fill("changed");
    await model.blur();
    await leave(page);
    const dialog = page.getByRole("alertdialog", { name: "Leave without saving?" });
    await expect(dialog).toBeVisible();
    await page.getByRole("button", { name: /Keep editing/ }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page).toHaveURL(/settings\/modelconfigs\/kagent\/llama-local/);
    await leave(page);
    await page.getByRole("button", { name: /^Leave$/ }).click();
    await expect(page).not.toHaveURL(/settings\/modelconfigs\/kagent\/llama-local/);
  });

  test("keyboard only: tab to a field, edit, undo, review", async ({ page }) => {
    await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
    const model = page.getByRole("textbox", { name: /^Model/ });
    await model.focus();
    await page.keyboard.press("Control+a");
    await page.keyboard.type("kb");
    await page.keyboard.press("Tab");
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toContainText("1 change");
    if ((page.viewportSize()?.width ?? 0) >= 840) {
      await page.getByRole("button", { name: "Undo" }).focus();
      await page.keyboard.press("Enter");
    } else {
      await page.getByRole("button", { name: /More actions/ }).click();
      await page.getByRole("menuitem", { name: "Undo" }).click();
    }
    await expect(model).toHaveValue("llm");
    await expect(page.getByRole("region", { name: "Unsaved changes" })).toHaveCount(0);
    await model.focus();
    await page.keyboard.press("Control+a");
    await page.keyboard.type("kb2");
    await page.getByRole("button", { name: "Review and save" }).focus();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("button", { name: /^Save$/ })).toBeVisible();
  });

  test("create a new object and delete it", async ({ page }) => {
    await page.goto(`/settings/modelconfigs${Q}`);
    await page.getByRole("button", { name: "New model config" }).click();
    await page.getByRole("textbox", { name: "Name" }).fill("fresh-model");
    await page.getByRole("button", { name: "Continue" }).click();
    await expect(page).toHaveURL(/_new/);
    await page.getByRole("textbox", { name: /^Model/ }).fill("m-1");
    await page.getByRole("button", { name: "Review and create" }).click();
    await page.getByRole("button", { name: /^Create$/ }).click();
    await expect(page).toHaveURL(/settings\/modelconfigs\/kagent\/fresh-model/);
    await page.getByRole("button", { name: /More actions for fresh-model/ }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("button", { name: /^Delete$/ }).last().click();
    await expect(page.getByRole("link", { name: /fresh-model/ })).toHaveCount(0);
  });

  test("the list says so when the server is unreachable", async ({ page }) => {
    await page.goto(`/settings/modelconfigs?scenario=errors&clock=frozen`);
    await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible();
  });
});

for (const scheme of ["light", "dark"] as const) {
  test.describe(`axe ${scheme}`, () => {
    test.use({ colorScheme: scheme });
    for (const [route, ready] of [
      ["/settings/modelconfigs/kagent/llama-local", "Model"],
      ["/settings/modelconfigs/kagent/claude-opus-5-5", "Model"],
      ["/settings/agenttemplates", /Agent templates|Pick a kind to see its objects\./],
    ] as const) {
      test(route, async ({ page }) => {
        await page.goto(`${route}${Q}`);
        await expect(page.getByText(ready).locator("visible=true").first()).toBeVisible();
        await page.waitForTimeout(400);
        const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
        expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`)).toEqual([]);
      });
    }
    test("yaml tab and review", async ({ page }) => {
      await page.goto(`/settings/modelconfigs/kagent/llama-local${Q}`);
      await page.getByRole("tab", { name: "YAML" }).click();
      await expect(page.locator(".cm-content")).toBeVisible();
      let r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
      expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`)).toEqual([]);
      await cmLine(page, "provider").click();
      await page.keyboard.press("End");
      await page.keyboard.type("x");
      await page.getByRole("button", { name: "Review and save" }).click();
      await expect(page.locator(".object-review")).toBeVisible();
      r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
      expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`)).toEqual([]);
    });
  });
}
