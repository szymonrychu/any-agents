// Design rules for screens: no hard-coded colors and no pixel font sizes in src/features and src/app.
// Tokens come from src/theme; type comes from the .type-* classes.
import { readdir, readFile } from "node:fs/promises";
import { join } from "node:path";

const HEX = /#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{4}|[0-9a-fA-F]{3})\b/;
const PX_FONT_CSS = /font-size\s*:\s*-?\d*\.?\d+px/i;
const PX_FONT_JS = /font-?[sS]ize["']?\s*[:=]\s*(?:["'`]\s*)?-?\d*\.?\d+(?:px)?\s*["'`]?[,}\s]/;
const RGB = /\b(?:rgb|rgba|hsl|hsla)\(\s*\d/i;

/** Returns [{line, rule, text}] for one file's text. A line may opt out with "design-rules-ignore". */
export function findViolations(text) {
  const out = [];
  text.split("\n").forEach((raw, i) => {
    if (raw.includes("design-rules-ignore")) return;
    const line = raw.replace(/\/\*.*?\*\//g, "").replace(/\/\/.*$/, (m) => (raw.includes("://") ? m : ""));
    if (HEX.test(line)) out.push({ line: i + 1, rule: "hex-color", text: raw.trim() });
    if (RGB.test(line)) out.push({ line: i + 1, rule: "color-function", text: raw.trim() });
    if (PX_FONT_CSS.test(line) || PX_FONT_JS.test(line)) out.push({ line: i + 1, rule: "px-font-size", text: raw.trim() });
  });
  return out;
}

async function* walk(dir) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(path);
    else if (/\.(css|ts|tsx)$/.test(entry.name) && !/\.test\.tsx?$/.test(entry.name)) yield path;
  }
}

export async function checkTree(roots) {
  const found = [];
  for (const root of roots) {
    try {
      for await (const file of walk(root)) {
        for (const v of findViolations(await readFile(file, "utf8"))) found.push({ file, ...v });
      }
    } catch (e) {
      if (e.code !== "ENOENT") throw e;
    }
  }
  return found;
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const found = await checkTree(["src/features", "src/app"]);
  for (const v of found) console.error(`${v.file}:${v.line} ${v.rule}: ${v.text}`);
  if (found.length) {
    console.error(`${found.length} design rule violation(s). Use --md-sys-* or --app-* tokens and .type-* classes.`);
    process.exit(1);
  }
  console.log("design rules: ok");
}
