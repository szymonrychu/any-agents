import type cytoscape from "cytoscape";

export type Layout = "fcose" | "dagre";

export interface Loaded {
  cytoscape: typeof cytoscape;
  extended: boolean;
}

const loaded = new Map<Layout, Promise<Loaded>>();

async function importLayout(layout: Layout) {
  return (await (layout === "fcose" ? import("cytoscape-fcose") : import("cytoscape-dagre"))).default;
}

const SHEET_ID = "__________cytoscape_stylesheet";

function claimStylesheet() {
  if (document.getElementById(SHEET_ID)) return;
  const stub = document.createElement("meta");
  stub.id = SHEET_ID;
  document.head.append(stub);
}

export function loadGraph(layout: Layout): Promise<Loaded> {
  claimStylesheet();
  let p = loaded.get(layout);
  if (!p) {
    p = (async () => {
      const [{ default: cy }, ext] = await Promise.all([import("cytoscape"), importLayout(layout).catch(() => null)]);
      if (ext) cy.use(ext);
      return { cytoscape: cy, extended: !!ext };
    })();
    p.catch(() => loaded.delete(layout));
    loaded.set(layout, p);
  }
  return p;
}
