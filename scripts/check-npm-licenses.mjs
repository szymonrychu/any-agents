// Run from web/: fails when a runtime dependency (npm ls --omit=dev) has a license outside the allowlist.
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const allowed = new Set(["MIT", "ISC", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "OFL-1.1", "0BSD", "Unlicense", "CC0-1.0", "BlueOak-1.0.0"]);

// An SPDX expression passes when every AND part has an allowed OR alternative.
function ok(expr) {
  return expr
    .split(/\s+AND\s+/)
    .every((part) => part.replace(/[()]/g, "").split(/\s+OR\s+/).some((l) => allowed.has(l.trim())));
}

const paths = execFileSync("npm", ["ls", "--omit=dev", "--all", "--parseable", "--long"], { encoding: "utf8", maxBuffer: 1 << 26 })
  .split("\n")
  .map((l) => l.split(":")[0])
  .filter(Boolean);
const bad = [];
for (const p of new Set(paths)) {
  let pkg;
  try {
    pkg = JSON.parse(readFileSync(join(p, "package.json"), "utf8"));
  } catch {
    continue;
  }
  if (!pkg.name || p.endsWith("/web")) continue;
  const lic = typeof pkg.license === "string" ? pkg.license : pkg.license?.type ?? (pkg.licenses ?? []).map((x) => x.type).join(" OR ");
  if (!lic || !ok(lic)) bad.push(`${pkg.name}@${pkg.version}: ${lic || "no license field"}`);
}
if (bad.length) {
  console.error("licenses outside the allowlist:\n" + bad.join("\n"));
  process.exit(1);
}
console.log(`${new Set(paths).size - 1} runtime packages, all licenses allowed`);
