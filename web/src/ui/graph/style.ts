import type { StylesheetJson } from "cytoscape";

export type Tokens = Record<string, string>;

const color = (name: string) => `--md-sys-color-${name}`;

const CATEGORY_ROLES = [
  "primary",
  "secondary",
  "tertiary",
  "error",
  "primary-container",
  "secondary-container",
  "tertiary-container",
  "error-container",
] as const;

const STATUS_ROLES: Record<string, [string, string]> = {
  draft: ["surface-container-high", "outline"],
  todo: ["surface-container-high", "outline"],
  in_progress: ["secondary-container", "secondary"],
  review: ["tertiary-container", "tertiary"],
  approved: ["primary-container", "primary"],
  done: ["primary-container", "primary"],
  blocked: ["error-container", "error"],
  dropped: ["surface-container-high", "outline"],
  archived: ["surface-container-high", "outline"],
};

const TOKEN_NAMES = [
  ...new Set([
    ...CATEGORY_ROLES,
    ...Object.values(STATUS_ROLES).flat(),
    "surface",
    "on-surface",
    "on-surface-variant",
    "outline-variant",
    "surface-container",
  ]),
].map(color);

export function readTokens(root: HTMLElement = document.documentElement): Tokens {
  const cs = getComputedStyle(root);
  return Object.fromEntries(TOKEN_NAMES.map((n) => [n, cs.getPropertyValue(n).trim()]));
}

const tokenOf = (tokens: Tokens, role: string) => tokens[color(role)] ?? "";

export function categoryColours(keys: string[], tokens: Tokens): Record<string, string> {
  const counts = new Map<string, number>();
  for (const k of keys) counts.set(k, (counts.get(k) ?? 0) + 1);
  const order = [...counts.keys()].sort((a, b) => counts.get(b)! - counts.get(a)! || (a < b ? -1 : 1));
  return Object.fromEntries(order.map((k, i) => [k, tokenOf(tokens, CATEGORY_ROLES[i % CATEGORY_ROLES.length]!)]));
}

export function statusTone(status: string | undefined, tokens: Tokens): { fill: string; border: string } {
  const [fill, border] = STATUS_ROLES[status ?? ""] ?? STATUS_ROLES.todo!;
  return { fill: tokenOf(tokens, fill), border: tokenOf(tokens, border) };
}

export interface ProgressFill {
  id: string;
  fill: string;
  percent: number;
}

export type RankDir = "LR" | "TB";

export function stylesheet(tokens: Tokens, layout: "fcose" | "dagre", rankDir: RankDir, fills: ProgressFill[]): StylesheetJson {
  const t = (n: string) => tokenOf(tokens, n);
  const ink = t("on-surface");
  const surface = t("surface");
  const edge = t("outline-variant");
  const accent = t("primary");
  const warn = t("error");
  const card = layout === "dagre";
  return [
    {
      selector: "node",
      style: {
        "background-color": "data(fill)",
        width: "data(w)",
        height: "data(h)",
        "border-width": card ? 1.5 : 1,
        "border-color": card ? "data(border)" : surface,
        label: card ? "data(text)" : "",
        color: ink,
        "font-size": 11,
        "min-zoomed-font-size": card ? 6 : 0,
        "text-valign": card ? "center" : "bottom",
        "text-halign": "center",
        "text-margin-y": card ? 0 : 3,
        "text-wrap": card ? "wrap" : "ellipsis",
        "text-max-width": card ? "data(tw)" : "150px",
        "text-outline-color": surface,
        "text-outline-width": card ? 0 : 2,
        "text-outline-opacity": 0.9,
        shape: card ? "round-rectangle" : "ellipse",
      },
    },
    { selector: "node.lbl, node.hl, node.hov, node.match, node:selected, node.all-labels", style: { label: "data(text)" } },
    { selector: "node.query", style: { shape: "diamond", "background-color": warn, width: 26, height: 26, "font-weight": 600 } },
    { selector: "node.blocked", style: { "border-color": warn, "border-style": "dashed", "border-width": 2 } },
    { selector: "node.dim", style: { opacity: 0.55 } },
    {
      selector: "edge",
      style: {
        width: 1,
        "line-color": edge,
        opacity: 0.55,
        "curve-style": card ? "taxi" : "bezier",
        "taxi-direction": rankDir === "LR" ? "rightward" : "downward",
        "target-arrow-shape": "triangle",
        "target-arrow-color": edge,
        "arrow-scale": 0.7,
        "font-size": 9,
        color: t("on-surface-variant"),
        "text-rotation": "autorotate",
        "text-background-color": surface,
        "text-background-opacity": 0.9,
        "text-background-padding": "2px",
      },
    },
    { selector: "edge.dashed", style: { "line-style": "dashed" } },
    { selector: "edge.dotted", style: { "line-style": "dotted", "target-arrow-shape": "none" } },
    { selector: "edge.open", style: { "line-color": warn, "target-arrow-color": warn, opacity: 1 } },
    { selector: "edge.similar", style: { "target-arrow-shape": "none", opacity: 0.3 } },
    {
      selector: "edge.hl, edge.hov",
      style: { label: "data(label)", opacity: 1, width: 2, "line-color": accent, "target-arrow-color": accent, "z-index": 9 },
    },
    { selector: "node.hl, node.hov", style: { "min-zoomed-font-size": 0, "z-index": 10 } },
    { selector: "node.match", style: { "border-width": 3, "border-color": warn, "z-index": 11 } },
    { selector: "node:selected", style: { "border-width": 3, "border-color": accent, "border-style": "solid", "z-index": 12 } },
    { selector: ".faded", style: { opacity: 0.12, "text-opacity": 0 } },
    { selector: ".off", style: { display: "none" } },
    ...fills.map(
      (f): StylesheetJson[number] => ({
        selector: `node[id = "${f.id.replace(/["\\]/g, "\\$&")}"]`,
        style: {
          "background-fill": "linear-gradient",
          "background-gradient-direction": "to-right",
          "background-gradient-stop-colors": [t("primary-container"), t("primary-container"), f.fill, f.fill],
          "background-gradient-stop-positions": ["0%", `${f.percent}%`, `${f.percent}%`, "100%"],
        },
      }),
    ),
  ];
}
