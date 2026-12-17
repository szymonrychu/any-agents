// The production bundle must not carry the mock backend or its fixtures.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

const MARKERS = ["any-agents-mock-backend-marker", "__anyAgentsMock", "Rotate Registry robot token"];

function* walk(dir) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, e.name);
    if (e.isDirectory()) yield* walk(path);
    else if (/\.(js|mjs|html|css)$/.test(e.name)) yield path;
  }
}

const hits = [];
for (const file of walk("dist")) {
  const text = readFileSync(file, "utf8");
  for (const m of MARKERS) if (text.includes(m)) hits.push(`${file}: ${m}`);
}
if (hits.length) {
  console.error(`The production bundle contains the mock:\n${hits.join("\n")}`);
  process.exit(1);
}
console.log("dist: no mock in the production bundle");
