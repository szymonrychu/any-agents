const BY_EXTENSION: Record<string, string> = {
  yaml: "yaml", yml: "yaml", gotmpl: "yaml", lock: "yaml",
  json: "json", md: "markdown", markdown: "markdown",
  ts: "typescript", tsx: "tsx", js: "javascript", mjs: "javascript", cjs: "javascript", jsx: "jsx",
  go: "go", py: "python", sh: "bash", bash: "bash", zsh: "bash",
  tf: "hcl", hcl: "hcl", tfvars: "hcl",
  css: "css", html: "markup", xml: "markup", svg: "markup",
  toml: "toml", ini: "ini", cfg: "ini", sql: "sql", rs: "rust", java: "java", cs: "csharp",
};

const BY_NAME: Record<string, string> = {
  dockerfile: "docker",
  makefile: "makefile",
};

/** The highlighting language for a path, or null for plain text. */
export function languageFor(path: string): string | null {
  const name = (path.split("/").pop() ?? path).toLowerCase();
  if (BY_NAME[name]) return BY_NAME[name]!;
  const dot = name.lastIndexOf(".");
  if (dot < 0) return null;
  return BY_EXTENSION[name.slice(dot + 1)] ?? null;
}
