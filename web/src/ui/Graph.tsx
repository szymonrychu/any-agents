import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { Core, ElementDefinition, LayoutOptions, NodeSingular } from "cytoscape";
import { Button } from "./Button";
import { SearchField } from "./Fields";
import { loadGraph, type Layout } from "./graph/load";
import { categoryColours, readTokens, statusTone, stylesheet, type ProgressFill, type RankDir } from "./graph/style";

export interface GraphNode {
  id: string;
  label: string;
  group?: string;
  status?: string;
  progress?: number;
  blocked?: boolean;
  dim?: boolean;
  query?: boolean;
}

export interface GraphEdge {
  id: string;
  source: string;
  target: string;
  label?: string;
  dashed?: boolean;
  dotted?: boolean;
  open?: boolean;
  similar?: boolean;
  score?: number;
}

export interface GraphProps {
  nodes: GraphNode[];
  edges: GraphEdge[];
  layout: Layout;
  colourBy: "group" | "status";
  rankDir?: RankDir;
  label: string;
  onSelect?: (id: string | null) => void;
  onOpen?: (id: string) => void;
}

const CARD_W = 232;
const CARD_CHARS = 33;
const LINE_H = 14;
const PAD = 16;

const keyOf = (n: GraphNode, colourBy: "group" | "status") => (colourBy === "group" ? n.group : n.status) ?? "";

function lineCount(label: string): number {
  return label.split("\n").reduce((n, l) => n + Math.max(1, Math.ceil(l.length / CARD_CHARS)), 0);
}

function layoutOptions(layout: Layout, extended: boolean, rankDir: RankDir): LayoutOptions {
  if (layout === "dagre") {
    return extended
      ? ({ name: "dagre", rankDir, nodeSep: 12, rankSep: 56, edgeSep: 8, fit: false, animate: false } as LayoutOptions)
      : { name: "breadthfirst", directed: true, fit: false, animate: false, spacingFactor: 1.1 };
  }
  return extended
    ? ({
        name: "fcose",
        quality: "default",
        randomize: true,
        animate: false,
        nodeDimensionsIncludeLabels: false,
        packComponents: true,
        tile: true,
        nodeRepulsion: 20000,
        idealEdgeLength: (e: { hasClass: (c: string) => boolean }) => (e.hasClass("similar") ? 140 : 90),
        edgeElasticity: (e: { hasClass: (c: string) => boolean }) => (e.hasClass("similar") ? 0.15 : 0.4),
        gravity: 0.3,
        gravityRange: 3.2,
        nodeSeparation: 80,
        numIter: 2500,
        padding: 24,
      } as LayoutOptions)
    : { name: "cose", animate: false, componentSpacing: 60, nodeRepulsion: () => 9000, padding: 24 };
}

export function Graph({ nodes, edges, layout, colourBy, rankDir = "LR", label, onSelect, onOpen }: GraphProps): ReactNode {
  const box = useRef<HTMLDivElement>(null);
  const cyRef = useRef<Core | null>(null);
  const handlers = useRef({ onSelect, onOpen });
  useEffect(() => {
    handlers.current = { onSelect, onOpen };
  });
  const [state, setState] = useState<"loading" | "ready" | "failed">("loading");
  const [fallback, setFallback] = useState(false);
  const [find, setFind] = useState("");
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  const [swatches, setSwatches] = useState<Record<string, string>>({});
  const api = useRef<{ fit: (animate: boolean) => void; focus: (n: NodeSingular) => void } | null>(null);

  const legend = useMemo(() => {
    const counts = new Map<string, number>();
    for (const n of nodes) {
      if (n.query) continue;
      const k = keyOf(n, colourBy);
      counts.set(k, (counts.get(k) ?? 0) + 1);
    }
    return [...counts].sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1));
  }, [nodes, colourBy]);

  useEffect(() => {
    let cancelled = false;
    let cy: Core | null = null;
    let observer: MutationObserver | null = null;
    const degree = new Map<string, number>();
    for (const e of edges) {
      if (e.dotted || e.similar) continue;
      degree.set(e.source, (degree.get(e.source) ?? 0) + 1);
      degree.set(e.target, (degree.get(e.target) ?? 0) + 1);
    }
    const card = layout === "dagre";
    const keys = nodes.filter((n) => !n.query).map((n) => keyOf(n, colourBy));

    loadGraph(layout)
      .then(({ cytoscape, extended }) => {
        const host = box.current;
        if (cancelled || !host) return;
        setFallback(!extended);
        const elements: ElementDefinition[] = [
          ...nodes.map((n): ElementDefinition => {
            const lines = lineCount(n.label);
            const links = degree.get(n.id) ?? 0;
            const size = 10 + Math.min(26, 4 * Math.sqrt(links));
            return {
              group: "nodes",
              data: {
                id: n.id,
                text: n.label,
                key: keyOf(n, colourBy),
                status: n.status,
                progress: n.progress,
                links,
                w: card ? CARD_W : size,
                h: card ? lines * LINE_H + PAD : size,
                tw: CARD_W - PAD,
              },
              classes: [n.query && "query", n.blocked && "blocked", n.dim && "dim"].filter(Boolean).join(" "),
            };
          }),
          ...edges.map(
            (e): ElementDefinition => ({
              group: "edges",
              data: { id: e.id, source: e.source, target: e.target, label: e.label ?? "", score: e.score },
              classes: [e.dashed && "dashed", e.dotted && "dotted", e.open && "open", e.similar && "similar"].filter(Boolean).join(" "),
            }),
          ),
        ];
        const big = nodes.length > 150;
        cy = cytoscape({
          container: host,
          elements,
          minZoom: 0.05,
          maxZoom: 4,
          textureOnViewport: big,
          hideEdgesOnViewport: big,
          boxSelectionEnabled: false,
        });
        const c = cy;
        cyRef.current = c;

        const paint = () => {
          const t = readTokens();
          const cols = categoryColours(keys, t);
          setSwatches(colourBy === "group" ? cols : Object.fromEntries(keys.map((k) => [k, statusTone(k, t).fill])));
          const fills: ProgressFill[] = [];
          c.nodes().forEach((n) => {
            if (n.hasClass("query")) return;
            const tone = colourBy === "group" ? { fill: cols[n.data("key") ?? ""] ?? "", border: t["--md-sys-color-surface"] } : statusTone(n.hasClass("blocked") ? "blocked" : n.data("status"), t);
            n.data({ fill: tone.fill, border: tone.border });
            const p = n.data("progress");
            if (typeof p === "number" && !n.hasClass("blocked")) fills.push({ id: n.id(), fill: tone.fill, percent: Math.round(p) });
          });
          c.style(stylesheet(t, layout, rankDir, fills));
        };
        paint();

        const ranked = c.nodes().not(".query").sort((a, b) => b.data("links") - a.data("links") || (a.data("text") < b.data("text") ? -1 : 1));
        let baseZoom = 1;
        let pending = false;
        const updateLabels = () => {
          pending = false;
          if (card) return;
          const visible = ranked.filter(":visible");
          const r = c.zoom() / baseZoom;
          const budget = r >= 2.5 ? visible.length : Math.max(8, Math.round(visible.length * Math.min(1, 0.1 * r * r)));
          const z = c.zoom();
          c.style().selector("node").style({ "font-size": Math.max(4, 12 / z), "text-max-width": `${160 / z}px`, "text-margin-y": 3 / z }).update();
          c.batch(() => {
            c.nodes().removeClass("lbl");
            visible.slice(0, budget).addClass("lbl");
          });
        };
        const fit = (animate: boolean) => {
          const eles = c.elements(":visible");
          const done = () => {
            const limit = card ? 1 : 1.4;
            if (c.zoom() > limit) {
              c.zoom(limit);
              c.center(eles);
            }
            baseZoom = c.zoom();
            updateLabels();
          };
          if (animate) c.animate({ fit: { eles, padding: 30 } }, { duration: 250, complete: done });
          else {
            c.fit(eles, 30);
            done();
          }
        };
        c.on("zoom", () => {
          if (!pending) {
            pending = true;
            requestAnimationFrame(updateLabels);
          }
        });

        c.elements(":visible").layout(layoutOptions(layout, extended, rankDir)).run();
        fit(false);

        const clear = () => {
          c.elements().removeClass("faded hl");
          c.nodes().unselect();
          handlers.current.onSelect?.(null);
        };
        const focus = (n: NodeSingular) => {
          c.elements().removeClass("hl").addClass("faded");
          const hood = n.closedNeighborhood();
          hood.removeClass("faded");
          hood.edges().addClass("hl");
          c.nodes().unselect();
          n.select();
          handlers.current.onSelect?.(n.id());
        };
        c.on("tap", "node", (ev) => focus(ev.target));
        c.on("tap", (ev) => {
          if (ev.target === c) clear();
        });
        c.on("dbltap", "node", (ev) => handlers.current.onOpen?.(ev.target.id()));
        c.on("mouseover", "node", (ev) => {
          ev.target.addClass("hov");
          ev.target.connectedEdges().addClass("hov");
        });
        c.on("mouseout", "node", (ev) => {
          ev.target.removeClass("hov");
          ev.target.connectedEdges().removeClass("hov");
        });
        c.on("mouseover", "edge", (ev) => ev.target.addClass("hov"));
        c.on("mouseout", "edge", (ev) => ev.target.removeClass("hov"));
        api.current = { fit, focus };

        observer = new MutationObserver(() => {
          paint();
          updateLabels();
        });
        observer.observe(document.documentElement, { attributes: true, attributeFilter: ["style", "data-theme"] });
        setState("ready");
      })
      .catch(() => {
        if (!cancelled) setState("failed");
      });

    return () => {
      cancelled = true;
      observer?.disconnect();
      cy?.destroy();
      cyRef.current = null;
      api.current = null;
    };
  }, [nodes, edges, layout, colourBy, rankDir]);

  useEffect(() => {
    const cy = cyRef.current;
    if (!cy) return;
    cy.nodes().forEach((n) => {
      n.toggleClass("off", hidden.has(n.data("key") ?? "") && !n.hasClass("query"));
    });
  }, [hidden, state]);

  useEffect(() => {
    const cy = cyRef.current;
    if (!cy) return;
    const t = find.trim().toLowerCase();
    cy.nodes().removeClass("match");
    if (t) cy.nodes().filter((n) => `${n.data("text")} ${n.id()}`.toLowerCase().includes(t)).addClass("match");
  }, [find, state]);

  const onFindKey = (e: React.KeyboardEvent) => {
    const cy = cyRef.current;
    if (e.key !== "Enter" || !cy) return;
    e.preventDefault();
    const m = cy.nodes(".match:visible");
    if (m.length === 1) {
      cy.animate({ center: { eles: m }, zoom: Math.max(cy.zoom(), 1) }, { duration: 250 });
      api.current?.focus(m[0]!);
    } else if (m.length) cy.animate({ fit: { eles: m, padding: 60 } }, { duration: 250 });
  };

  const toggle = (k: string) =>
    setHidden((h) => {
      const next = new Set(h);
      if (!next.delete(k)) next.add(k);
      return next;
    });

  return (
    <div className="ui-graph">
      <div className="ui-graph__bar" onKeyDown={onFindKey}>
        <SearchField label="Find in graph" value={find} onChange={setFind} />
        <Button variant="outlined" onClick={() => api.current?.fit(true)}>
          Fit
        </Button>
        {fallback && <span className="type-label-medium">Fallback layout</span>}
      </div>
      <div className="ui-graph__stage">
        <div ref={box} className="ui-graph__canvas" role="img" aria-label={label} />
        {state !== "ready" && (
          <p className="ui-graph__state type-body-medium" role="status">
            {state === "loading" ? "Loading graph" : "The graph could not be loaded"}
          </p>
        )}
      </div>
      {legend.length > 1 && (
        <div className="ui-graph__legend" role="group" aria-label={`Colour by ${colourBy}`}>
          {legend.map(([k, count]) => (
            <button key={k} type="button" className="ui-graph__legend-item type-label-medium" aria-pressed={!hidden.has(k)} onClick={() => toggle(k)}>
              <span className="ui-graph__swatch" style={{ "--ui-graph-swatch": swatches[k] } as React.CSSProperties} />
              {k || "(none)"} {count}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
