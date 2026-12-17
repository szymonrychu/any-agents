// Fails when src/api/generated differs from what the contract generates now.
import { execFileSync } from "node:child_process";
import { mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const committed = "src/api/generated";
const fresh = mkdtempSync(join(tmpdir(), "generated-"));

function files(root, dir = "") {
  return readdirSync(join(root, dir), { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(root, join(dir, e.name)) : [join(dir, e.name)],
  );
}

try {
  execFileSync("npx", ["openapi-ts"], { env: { ...process.env, GENERATE_API_OUT: fresh }, stdio: "ignore" });
  const a = files(committed).sort();
  const b = files(fresh).sort();
  const stale = [...new Set([...a, ...b])].filter(
    (f) => !a.includes(f) || !b.includes(f) || !readFileSync(join(committed, f)).equals(readFileSync(join(fresh, f))),
  );
  if (stale.length) {
    console.error(`src/api/generated is stale (${stale.join(", ")}). Run npm run generate:api and commit the result.`);
    process.exit(1);
  }
} finally {
  rmSync(fresh, { recursive: true, force: true });
}
