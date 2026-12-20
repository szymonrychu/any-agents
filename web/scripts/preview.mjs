/* global document */
// Takes screenshots of the built app (mock data, frozen clock) and writes ONE self-contained HTML file.
// Usage: PREVIEW_OUT=/path/to/preview.html npm run preview:shots   (PREVIEW_PORT optional, default 4291)
import { spawn, execFileSync } from "node:child_process";
import { mkdirSync, statSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "@playwright/test";

const out = process.env.PREVIEW_OUT;
if (!out) throw new Error("Set PREVIEW_OUT to the path of the HTML file to write.");
const port = Number(process.env.PREVIEW_PORT ?? 4291);
const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const base = `http://localhost:${port}`;
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

const SIZES = [
  { id: "pc", label: "PC", w: 1440, h: 900, dpr: 1, touch: false },
  { id: "tablet", label: "Tablet", w: 820, h: 1180, dpr: 1, touch: true },
  { id: "phone", label: "Phone", w: 390, h: 844, dpr: 2, touch: true },
];
const THEMES = ["light", "dark"];
const Q = "clock=frozen";

const clickTab = (name) => async (p) => {
  await p.getByRole("tab", { name, exact: true }).click();
  await p.waitForTimeout(400);
};
const goOffline = async (p) => {
  await p.evaluate("window.__anyAgentsMock.setOffline(true)");
  await p.waitForSelector("[data-testid=connection-banner]");
};
const showLanes = async (p) => {
  await p.getByRole("button", { name: "Show Navigation" }).click();
  await p.waitForTimeout(300);
};
const openPhoneMenu = async (p) => {
  await p.getByRole("button", { name: "Open navigation" }).click();
  await p.waitForTimeout(600);
};

/** Each screen: a sentence saying what to look at, the path, and optional steps after load. */
const SCREENS = [
  { id: "dashboard", title: "Dashboard", look: "The first row is the one to do next; the quiet rows below are one link each.", path: `/?${Q}` },
  { id: "agents", title: "Agents with a session", look: "The decision sits above the message field, and the list keeps its place beside the session.", path: `/agents/s-registry?${Q}` },
  { id: "review", title: "Review changes", look: "Files fold when viewed, and the bar at the bottom holds the one filled button.", path: `/agents/s-registry/review?${Q}`, ready: ".review__scroll table" },
  { id: "settings-form", title: "Settings, editable object in the form", look: "Each field says what it does, and the real path is under it in small type.", path: `/settings/modelconfigs/kagent/llama-local?${Q}` },
  { id: "settings-yaml", title: "Settings, the YAML view", look: "The same object as text, with the tabs switching between the two views.", path: `/settings/modelconfigs/kagent/llama-local?${Q}`, steps: clickTab("YAML") },
  { id: "settings-git", title: "Settings, object managed from git", look: "It is read only here, and the page says where it is managed.", path: `/settings/modelconfigs/kagent/claude-opus?${Q}` },
  { id: "webhook", title: "Webhook", look: "The address, the rules and the latest runs of one webhook.", path: `/webhooks/wh-github?${Q}` },
  { id: "schedule", title: "Schedule", look: "When it runs, what it asks the agent, and the latest runs.", path: `/schedules/sc-rotation?${Q}` },
];

/** Navigation shows five fixed states, not the three sizes. */
const NAV = [
  { id: "nav-phone", label: "Phone, menu open", size: SIZES[2], path: `/?${Q}`, steps: openPhoneMenu },
  { id: "nav-expanded", label: "Rail expanded", size: SIZES[0], path: `/agents/s-registry?${Q}`, rail: "collapsed", steps: showLanes },
  { id: "nav-settings", label: "Settings expanded", size: SIZES[0], path: `/settings/modelconfigs/kagent/llama-local?${Q}`, rail: "expanded" },
  { id: "nav-narrow", label: "Narrow window", size: { ...SIZES[1], w: 700, h: 900, label: "Narrow" }, path: `/?${Q}` },
  { id: "nav-hidden", label: "Rail hidden", size: SIZES[0], path: `/agents/s-registry?${Q}`, rail: "collapsed" },
];

const STATES = [
  { id: "state-calm", title: "Nothing needs you", look: "The sentence stands alone and no color asks for attention.", path: `/?${Q}&scenario=calm` },
  { id: "state-offline", title: "Lost connection", look: "A calm banner says what still works and when it tries again.", path: `/?${Q}`, steps: goOffline },
  { id: "state-empty", title: "Empty", look: "A new installation has one button and one sentence.", path: `/?${Q}&scenario=empty` },
  { id: "state-long", title: "Long names", look: "Long titles wrap or end in an ellipsis, never through a letter.", path: `/agents?${Q}&scenario=long` },
];

async function waitForServer() {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(base)).ok) return;
    } catch {
      /* not yet */
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error("The preview server did not start.");
}

async function shoot(browser, shot, size, theme) {
  const ctx = await browser.newContext({
    viewport: { width: size.w, height: size.h },
    deviceScaleFactor: size.dpr,
    hasTouch: size.touch,
    isMobile: size.id === "phone",
    colorScheme: theme,
  });
  if (shot.rail) await ctx.addInitScript((r) => localStorage.setItem("console.rail.v1", r), shot.rail);
  const page = await ctx.newPage();
  await page.goto(base + shot.path);
  await page.waitForSelector(shot.ready ?? "h1", { timeout: 20000 });
  await page.evaluate(() => document.fonts.ready);
  await page.waitForTimeout(shot.ready ? 3000 : 900);
  if (shot.steps) await shot.steps(page);
  await page.waitForTimeout(300);
  const buf = await page.screenshot({ type: "jpeg", quality: size.id === "phone" ? 72 : 80 });
  await ctx.close();
  return buf.toString("base64");
}

execFileSync("npm", ["run", "build:mock"], { cwd: root, stdio: "ignore" });
const server = spawn("npx", ["vite", "preview", "--outDir", "dist-mock", "--port", String(port), "--strictPort"], { cwd: root, stdio: "ignore" });
let html;
try {
  await waitForServer();
  const browser = await chromium.launch();
  const make = async (shot, sizes) => {
    const pics = [];
    for (const size of sizes) {
      const img = {};
      for (const theme of THEMES) img[theme] = await shoot(browser, shot, size, theme);
      pics.push({ size, img });
    }
    return pics;
  };
  const sections = [];
  for (const s of SCREENS) sections.push({ ...s, pics: await make(s, SIZES) });
  const nav = [];
  for (const n of NAV) nav.push({ ...n, pics: await make(n, [n.size]) });
  const states = [];
  for (const s of STATES) states.push({ ...s, pics: await make(s, SIZES) });
  await browser.close();

  const fig = (title, pics) =>
    pics
      .map(
        ({ size, img }) => `<figure>
  ${THEMES.map((t) => `<img data-theme="${t}" src="data:image/jpeg;base64,${img[t]}" alt="${esc(`${title}, ${size.label.toLowerCase()} ${size.w} by ${size.h}, ${t} theme`)}" width="${size.w}" height="${size.h}" loading="lazy">`).join("\n  ")}
  <figcaption>${esc(size.label)} ${size.w} x ${size.h}</figcaption>
</figure>`,
      )
      .join("\n");
  const block = (s, level = "h3") => `<section id="${s.id}">
<${level}>${esc(s.title ?? s.label)}</${level}>
<p>${esc(s.look ?? "")}</p>
<div class="pics">
${fig(s.title ?? s.label, s.pics)}
</div>
</section>`;

  html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>any-agents preview</title>
<style>
:root { color-scheme: light dark; --bg: #f7f9f9; --fg: #1a1c1c; --muted: #4b5252; --line: #c9d1d1; --accent: #00696b; }
body[data-theme=dark] { --bg: #101414; --fg: #e0e3e3; --muted: #a8b0b0; --line: #3a4141; --accent: #4fd8dc; }
* { box-sizing: border-box; }
body { margin: 0; background: var(--bg); color: var(--fg); font: 16px/1.5 system-ui, sans-serif; }
main { max-width: 72rem; margin: 0 auto; padding: 1rem 1rem 4rem; }
header.top { position: sticky; top: 0; z-index: 3; display: flex; flex-wrap: wrap; align-items: center; gap: .75rem; padding: .75rem 1rem; background: var(--bg); border-bottom: 1px solid var(--line); }
header.top h1 { margin: 0; font-size: 1.125rem; font-weight: 600; flex: 1 1 auto; }
.switch { display: inline-flex; border: 1px solid var(--line); border-radius: 999px; overflow: hidden; }
.switch button { min-height: 44px; min-width: 76px; padding: 0 1rem; border: 0; background: none; color: inherit; font: inherit; cursor: pointer; }
.switch button[aria-pressed=true] { background: var(--accent); color: var(--bg); }
.note { max-width: 40rem; color: var(--muted); }
h2 { margin: 3rem 0 .25rem; font-size: 1.375rem; }
h3 { margin: 2rem 0 .125rem; font-size: 1.0625rem; }
section p { max-width: 40rem; margin: 0 0 .75rem; color: var(--muted); }
.pics { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 1rem; }
figure { margin: 0; }
figure.dummy { display: none; }
figure img { display: block; height: auto; max-width: 100%; border: 1px solid var(--line); border-radius: 8px; cursor: zoom-in; }
.pics figure:nth-child(1) { flex: 1 1 30rem; }
.pics figure:nth-child(2) { flex: 0 1 18rem; }
.pics figure:nth-child(3) { flex: 0 1 12rem; }
section[data-one] .pics figure { flex: 0 1 28rem; }
figcaption { margin-top: .25rem; font-size: .875rem; color: var(--muted); }
body[data-theme=light] img[data-theme=dark], body[data-theme=dark] img[data-theme=light] { display: none; }
dialog { width: 100%; max-width: 100%; height: 100%; max-height: 100%; margin: 0; padding: 0; border: 0; background: var(--bg); }
dialog::backdrop { background: rgba(0,0,0,.6); }
dialog .bar { position: sticky; top: 0; display: flex; justify-content: flex-end; padding: .5rem; background: var(--bg); }
dialog .bar button { min-height: 44px; padding: 0 1.25rem; border: 1px solid var(--line); border-radius: 999px; background: none; color: inherit; font: inherit; }
dialog img { display: block; max-width: none; margin: 0 auto; }
dialog.fit img { max-width: 100%; height: auto; }
a { color: var(--accent); }
</style>
</head>
<body data-theme="light">
<header class="top">
<h1>any-agents preview</h1>
<div class="switch" role="group" aria-label="Theme">
<button type="button" data-set="light" aria-pressed="true">Light</button>
<button type="button" data-set="dark" aria-pressed="false">Dark</button>
</div>
</header>
<main>
<p class="note">All data on these screens is made up. The pictures come from the built app running on a built-in mock, with the clock frozen. Tap a picture to see it larger.</p>
<h2>Screens</h2>
${sections.map((s) => block(s)).join("\n")}
<h2>Navigation</h2>
<p class="note">The phone has a menu, a wide window has a rail that can be expanded, narrow or hidden.</p>
<section id="navigation" data-one>
<div class="pics">
${nav.map((n) => fig(n.label, n.pics).replace(/<figcaption>[^<]*<\/figcaption>/, `<figcaption>${esc(n.label)}</figcaption>`)).join("\n")}
</div>
</section>
<h2>States</h2>
${states.map((s) => block(s)).join("\n")}
</main>
<dialog id="big" aria-label="Picture, larger"><div class="bar"><button type="button" id="close">Close</button></div></dialog>
<script>
(() => {
  const body = document.body;
  const set = (t) => { body.dataset.theme = t; document.querySelectorAll(".switch button").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.set === t))); };
  set(matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
  document.querySelectorAll(".switch button").forEach((b) => b.addEventListener("click", () => set(b.dataset.set)));
  const dlg = document.getElementById("big");
  document.addEventListener("click", (e) => {
    const img = e.target.closest("figure img");
    if (!img) return;
    const big = new Image();
    big.src = img.src; big.alt = img.alt;
    dlg.querySelector("img")?.remove();
    dlg.append(big);
    dlg.classList.toggle("fit", innerWidth < img.naturalWidth);
    dlg.showModal();
  });
  document.getElementById("close").addEventListener("click", () => dlg.close());
  dlg.addEventListener("click", (e) => { if (e.target === dlg) dlg.close(); });
})();
</script>
</body>
</html>
`;
} finally {
  server.kill();
}
mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, html);
console.log(`${out} ${(statSync(out).size / 1048576).toFixed(1)} MB`);
