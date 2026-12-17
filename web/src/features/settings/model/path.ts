export type Path = readonly (string | number)[];

/** "spec.tools[0].mcp" for a path. Keys that need it are not quoted: kagent field names are plain. */
export function pathText(path: Path): string {
  let out = "";
  path.forEach((seg, i) => {
    if (typeof seg === "number") out += `[${seg}]`;
    else out += i === 0 ? seg : `.${seg}`;
  });
  return out;
}

/** The inverse of pathText. */
export function parsePathText(text: string): Path {
  const out: (string | number)[] = [];
  for (const m of text.matchAll(/([^.[\]]+)|\[(\d+)\]/g)) {
    if (m[2] !== undefined) out.push(Number(m[2]));
    else if (m[1] !== undefined) out.push(m[1]);
  }
  return out;
}

export const isPrefix = (a: Path, b: Path): boolean => a.length <= b.length && a.every((s, i) => s === b[i]);
export const samePath = (a: Path, b: Path): boolean => a.length === b.length && isPrefix(a, b);

/** Field name of the last segment, skipping list indexes: tools[0] gives "tools". */
export function lastKey(path: Path): string {
  for (let i = path.length - 1; i >= 0; i--) {
    const s = path[i];
    if (typeof s === "string") return s;
  }
  return "";
}

const ACRONYMS: Record<string, string> = {
  api: "API",
  url: "URL",
  uri: "URI",
  tls: "TLS",
  jwt: "JWT",
  mcp: "MCP",
  oidc: "OIDC",
  s3: "S3",
  id: "ID",
  ai: "AI",
  sse: "SSE",
  oci: "OCI",
  http: "HTTP",
  https: "HTTPS",
  ttl: "TTL",
  dns: "DNS",
  tcp: "TCP",
  cpu: "CPU",
  gpu: "GPU",
  llm: "LLM",
  yaml: "YAML",
  json: "JSON",
  sha: "SHA",
  ca: "CA",
  ip: "IP",
};

const PROPER: [RegExp, string][] = [
  [/\bopen AI\b/gi, "OpenAI"],
  [/\bgit lab\b/gi, "GitLab"],
  [/\bgit hub\b/gi, "GitHub"],
];

/** "apiKeySecretKey" becomes "API key secret key"; "openAI" becomes "OpenAI". */
export function plainTitle(field: string): string {
  const words = field
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1 $2")
    .replace(/[_-]+/g, " ")
    .trim()
    .split(/\s+/)
    .filter(Boolean);
  const out = words.map((w, i) => {
    const lower = w.toLowerCase();
    const acro = ACRONYMS[lower];
    if (acro) return acro;
    return i === 0 ? lower.charAt(0).toUpperCase() + lower.slice(1) : lower;
  });
  return PROPER.reduce((t, [re, to]) => t.replace(re, to), out.join(" "));
}

const SERVER_METADATA = new Set(["uid", "resourceVersion", "creationTimestamp", "generation", "managedFields", "ownerReferences", "selfLink", "deletionTimestamp", "deletionGracePeriodSeconds"]);

/** Fields the server owns: they are neither offered in the form nor counted as a change. */
export const isServerField = (path: Path): boolean => path[0] === "status" || (path[0] === "metadata" && typeof path[1] === "string" && SERVER_METADATA.has(path[1]));

/** A sentence starts with a capital. */
export const capitalize = (s: string): string => (s === "" ? s : s[0]!.toUpperCase() + s.slice(1));
