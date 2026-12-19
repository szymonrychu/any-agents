import type { StylesheetJson } from "cytoscape";

export type Tokens = Record<string, string>;

export interface GraphSlot {
  fill: string;
  border: string;
}

export interface GraphStyle {
  layout: { name: "fcose" | "dagre"; [option: string]: unknown };
  slots: Record<string, GraphSlot>;
  progress?: { direction: string; done: string };
  selectors: { selector: string; style: Record<string, unknown> }[];
}

const BASE_ROLES = ["surface", "on-surface", "on-surface-variant", "outline-variant", "primary", "error"];

const isColourKey = (k: string) => k === "color" || k.endsWith("-color");

const onRole = (fill: string): string => (/^(surface|outline|background)/.test(fill) ? "on-surface" : `on-${fill}`);

export function styleRoles(style: GraphStyle): string[] {
  const roles = new Set<string>(BASE_ROLES);
  for (const { fill, border } of Object.values(style.slots)) {
    roles.add(fill);
    roles.add(border);
    roles.add(onRole(fill));
  }
  if (style.progress) roles.add(style.progress.done);
  for (const rule of style.selectors) {
    for (const [k, v] of Object.entries(rule.style)) if (isColourKey(k) && typeof v === "string") roles.add(v);
    const bg = rule.style["background-color"];
    if (typeof bg === "string") roles.add(onRole(bg));
  }
  return [...roles];
}

export function readTokens(style: GraphStyle, root: HTMLElement = document.documentElement): Tokens {
  const cs = getComputedStyle(root);
  return Object.fromEntries(styleRoles(style).map((r) => [r, cs.getPropertyValue(`--md-sys-color-${r}`).trim()]));
}

export function slotTone(style: GraphStyle, slot: string | undefined, tokens: Tokens): GraphSlot {
  const s = style.slots[slot ?? ""];
  return { fill: tokens[s?.fill ?? ""] ?? "", border: tokens[s?.border ?? ""] ?? "" };
}

const resolved = (rule: Record<string, unknown>, tokens: Tokens) =>
  Object.fromEntries(Object.entries(rule).map(([k, v]) => [k, isColourKey(k) && typeof v === "string" ? (tokens[v] ?? v) : v]));

export interface ProgressFill {
  id: string;
  fill: string;
  percent: number;
}

export type RankDir = "LR" | "TB";

export function stylesheet(style: GraphStyle, tokens: Tokens, rankDir: RankDir, fills: ProgressFill[]): StylesheetJson {
  const t = (n: string) => tokens[n] ?? "";
  const ink = t("on-surface");
  const surface = t("surface");
  const edge = t("outline-variant");
  const accent = t("primary");
  const warn = t("error");
  const card = style.layout.name === "dagre";
  const done = t(style.progress?.done ?? "");
  const direction = style.progress?.direction ?? "to-right";
  const base: StylesheetJson = [
    {
      selector: "node",
      style: {
        "background-color": surface,
        width: card ? 232 : "data(w)",
        height: "data(h)",
        "border-width": 1,
        "border-color": surface,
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
  ];
  const slots: StylesheetJson = Object.entries(style.slots).map(([name, slot]) => ({
    selector: `node[slot = "${name.replace(/["\\]/g, "\\$&")}"]`,
    style: { "background-color": t(slot.fill), "border-color": t(slot.border) },
  }));
  const given: StylesheetJson = style.selectors.map((rule) => ({ selector: rule.selector, style: resolved(rule.style, tokens) }));
  const onFill: StylesheetJson = card
    ? [
        ...Object.entries(style.slots).map(([name, slot]) => ({ selector: `node[slot = "${name.replace(/["\\]/g, "\\$&")}"]`, style: { color: t(onRole(slot.fill)) } })),
        ...style.selectors.flatMap((rule) => (typeof rule.style["background-color"] === "string" ? [{ selector: rule.selector, style: { color: t(onRole(rule.style["background-color"])) } }] : [])),
      ]
    : [];
  const interaction: StylesheetJson = [
    {
      selector: "edge.hl, edge.hov",
      style: { label: "data(label)", opacity: 1, width: 2, "line-color": accent, "target-arrow-color": accent, "z-index": 9 },
    },
    { selector: "node.hl, node.hov", style: { "min-zoomed-font-size": 0, "z-index": 10 } },
    { selector: "node.match", style: { "border-width": 3, "border-color": warn, "z-index": 11 } },
    { selector: "node:selected", style: { "border-width": 3, "border-color": accent, "border-style": "solid", "z-index": 12 } },
    { selector: ".faded", style: { opacity: 0.12, "text-opacity": 0 } },
    { selector: ".off", style: { display: "none" } },
  ];
  const cardSize: StylesheetJson = card ? [{ selector: "node", style: { height: "data(h)", "text-max-width": "data(tw)" } }] : [];
  const progress = fills.map(
    (f): StylesheetJson[number] => ({
      selector: `node[id = "${f.id.replace(/["\\]/g, "\\$&")}"]`,
      style: {
        "background-fill": "linear-gradient",
        "background-gradient-direction": direction,
        "background-gradient-stop-colors": [done, done, f.fill, f.fill],
        "background-gradient-stop-positions": ["0%", `${f.percent}%`, `${f.percent}%`, "100%"],
        color: ink,
        "text-background-color": surface,
        "text-background-opacity": 0.85,
        "text-background-padding": "2px",
        "text-background-shape": "round-rectangle",
      },
    }),
  );
  return [...base, ...slots, ...given, ...onFill, ...interaction, ...cardSize, ...progress];
}
