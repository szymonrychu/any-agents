export interface ModelRef {
  collection: string;
  path: string;
}

export interface ModelLink {
  from: ModelRef;
  to: ModelRef;
  relation: string;
  origin?: string;
}

export interface ModelHit extends ModelRef {
  similarity: number;
  lexicalMatched: boolean;
  graphMatched: boolean;
  links: ModelLink[];
}

export interface Via {
  methods: string[];
  relation: string;
  seed: string;
}

export const RELATIONS = ["relates_to", "builds_on", "derived_from", "contradicts", "supersedes", "see_also"];

export const nodeId = (r: ModelRef) => `${r.collection}/${r.path}`;

export function viaOf(hits: ModelHit[], i: number): Via {
  const h = hits[i]!;
  const via: Via = { methods: [], relation: "", seed: "" };
  if (h.similarity > 0) via.methods.push("vector");
  if (h.lexicalMatched) via.methods.push("lexical");
  if (!h.graphMatched) return via;
  via.methods.push("graph");
  const self = nodeId(h);
  for (const l of h.links) {
    for (const other of [l.from, l.to]) {
      const id = nodeId(other);
      if (id === self) continue;
      const found = hits.some((o, j) => j !== i && nodeId(o) === id && (o.similarity > 0 || o.lexicalMatched));
      if (found) return { ...via, relation: l.relation, seed: id };
    }
  }
  return via;
}

export interface Related {
  relation: string;
  out: boolean;
  ingest: boolean;
  collection: string;
  path: string;
  foreign: boolean;
}

const same = (a: ModelRef, b: ModelRef) => a.collection === b.collection && a.path === b.path;

export function related(self: ModelRef, links: ModelLink[]): Related[] {
  const out: Related[] = [];
  const seen = new Set<string>();
  for (const l of links) {
    let other = l.to;
    let isOut = true;
    if (same(l.from, self)) other = l.to;
    else if (same(l.to, self)) {
      other = l.from;
      isOut = false;
    } else continue;
    const relation = l.relation || "relates_to";
    const key = `${relation}|${isOut}|${other.collection}|${other.path}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ relation, out: isOut, ingest: l.origin === "ingest", collection: other.collection, path: other.path, foreign: other.collection !== self.collection });
  }
  const rank = (r: string) => RELATIONS.indexOf(r);
  return out.sort(
    (a, b) =>
      Number(b.out) - Number(a.out) ||
      rank(a.relation) - rank(b.relation) ||
      (a.collection < b.collection ? -1 : a.collection > b.collection ? 1 : 0) ||
      (a.path < b.path ? -1 : a.path > b.path ? 1 : 0),
  );
}

export function splitRelated<T>(rs: T[], n: number): { head: T[]; rest: T[] } {
  return rs.length <= n ? { head: rs, rest: [] } : { head: rs.slice(0, n), rest: rs.slice(n) };
}

export interface RagGraphNode {
  id: string;
  label: string;
  collection?: string;
  path?: string;
  degree: number;
}

export interface RagGraphEdge {
  id: string;
  source: string;
  target: string;
  label: string;
  dashed?: boolean;
  similar?: boolean;
  score?: number;
}

export interface RagGraph {
  nodes: RagGraphNode[];
  edges: RagGraphEdge[];
}

export function shortName(path: string): string {
  const name = path.slice(path.lastIndexOf("/") + 1) || path;
  return name.replace(/\.(md|markdown)$/i, "") || name;
}

export const docNode = (r: ModelRef, degree: number): RagGraphNode => ({ id: nodeId(r), label: shortName(r.path), collection: r.collection, path: r.path, degree });

export const linkEdge = (l: ModelLink): RagGraphEdge => ({
  id: `${nodeId(l.from)}>${nodeId(l.to)}>${l.relation}`,
  source: nodeId(l.from),
  target: nodeId(l.to),
  label: l.relation,
  dashed: l.origin === "ingest" || undefined,
});

export function searchSubgraph(query: string, hits: ModelHit[]): RagGraph {
  const g: RagGraph = { nodes: [{ id: "query", label: query, degree: 0 }], edges: [] };
  const seen = new Set<string>();
  hits.forEach((h, i) => {
    const id = nodeId(h);
    if (seen.has(id)) return;
    seen.add(id);
    g.nodes.push(docNode(h, 0));
    const methods = viaOf(hits, i).methods;
    if (methods.length) g.edges.push({ id: `query>${id}`, source: "query", target: id, label: methods.join(", ") });
  });
  const linked = new Set<string>();
  for (const h of hits) {
    for (const l of h.links) {
      const e = linkEdge(l);
      if (seen.has(e.source) && seen.has(e.target) && !linked.has(e.id)) {
        linked.add(e.id);
        g.edges.push(e);
      }
    }
  }
  return g;
}

export interface SimilarLink {
  from: ModelRef;
  to: ModelRef;
  score: number;
}

export function mergeSimilar(g: RagGraph, similar: SimilarLink[]): RagGraph {
  const edges = similar.map((l): RagGraphEdge => {
    const a = nodeId(l.from);
    const b = nodeId(l.to);
    return { id: `sim>${a}>${b}`, source: a, target: b, label: `similar ${l.score.toFixed(2)}`, similar: true, score: l.score };
  });
  return { nodes: g.nodes, edges: [...g.edges, ...edges] };
}

export interface LineMark {
  hit: boolean;
  first: boolean;
}

export function lineMarks(start: number, end: number): (line: number) => LineMark {
  return (line) => ({ hit: line >= start && line <= end, first: line === start });
}
