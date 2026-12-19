import { describe, expect, it } from "vitest";
import { lineMarks, mergeSimilar, related, searchSubgraph, splitRelated, viaOf, type ModelHit, type ModelLink } from "./model";

const ref = (path: string, collection = "notes") => ({ collection, path });
const link = (from: string, to: string, relation: string, origin = ""): ModelLink => ({ from: ref(from), to: ref(to), relation, origin });
const hit = (path: string, over: Partial<ModelHit> = {}): ModelHit => ({
  ...ref(path),
  similarity: 0,
  lexicalMatched: false,
  graphMatched: false,
  links: [],
  ...over,
});

describe("viaOf", () => {
  it("names the methods and the graph relation and seed", () => {
    const hits = [
      hit("a.md", { similarity: 0.8, lexicalMatched: true }),
      hit("b.md", { graphMatched: true, links: [link("b.md", "a.md", "builds_on")] }),
      hit("c.md", { graphMatched: true }),
    ];
    expect(viaOf(hits, 0)).toEqual({ methods: ["vector", "lexical"], relation: "", seed: "" });
    expect(viaOf(hits, 1)).toEqual({ methods: ["graph"], relation: "builds_on", seed: "notes/a.md" });
    expect(viaOf(hits, 2)).toEqual({ methods: ["graph"], relation: "", seed: "" });
  });
});

describe("related", () => {
  const self = ref("a.md");
  const links = [
    link("x.md", "a.md", "see_also"),
    link("a.md", "z.md", "relates_to"),
    link("a.md", "b.md", "builds_on", "ingest"),
    link("a.md", "b.md", "builds_on"),
    { from: ref("a.md"), to: ref("o.md", "other"), relation: "", origin: "" },
    link("p.md", "q.md", "relates_to"),
  ];

  it("splits links into out and in, outgoing first by relation order, deduplicated", () => {
    expect(related(self, links).map((r) => [r.out, r.relation, r.collection, r.path, r.foreign, r.ingest])).toEqual([
      [true, "relates_to", "notes", "z.md", false, false],
      [true, "relates_to", "other", "o.md", true, false],
      [true, "builds_on", "notes", "b.md", false, true],
      [false, "see_also", "notes", "x.md", false, false],
    ]);
  });

  it("splitRelated gives the head and the rest", () => {
    const rs = related(self, links);
    const { head, rest } = splitRelated(rs, 3);
    expect(head).toHaveLength(3);
    expect(rest).toHaveLength(1);
    expect(splitRelated(rs, 9)).toEqual({ head: rs, rest: [] });
  });
});

describe("search subgraph", () => {
  const hits = [
    hit("dir/a.md", { similarity: 0.9, links: [link("dir/a.md", "b.markdown", "builds_on"), link("dir/a.md", "gone.md", "see_also")] }),
    hit("b.markdown", { lexicalMatched: true, links: [link("dir/a.md", "b.markdown", "builds_on")] }),
    hit("c.md"),
  ];

  it("has the query node, the hits, the links among hits and the similar edges", () => {
    const g = mergeSimilar(searchSubgraph("auth", hits), [{ from: ref("dir/a.md"), to: ref("b.markdown"), score: 0.874 }]);
    expect(g.nodes.map((n) => [n.id, n.label])).toEqual([
      ["query", "auth"],
      ["notes/dir/a.md", "a"],
      ["notes/b.markdown", "b"],
      ["notes/c.md", "c"],
    ]);
    expect(g.edges.map((e) => [e.id, e.label, e.similar ?? false])).toEqual([
      ["query>notes/dir/a.md", "vector", false],
      ["query>notes/b.markdown", "lexical", false],
      ["notes/dir/a.md>notes/b.markdown>builds_on", "builds_on", false],
      ["sim>notes/dir/a.md>notes/b.markdown", "similar 0.87", true],
    ]);
  });
});

describe("lineMarks", () => {
  it("marks the chunk range and its first line", () => {
    const mark = lineMarks(3, 5);
    expect([2, 3, 4, 5, 6].map((n) => mark(n))).toEqual([
      { hit: false, first: false },
      { hit: true, first: true },
      { hit: true, first: false },
      { hit: true, first: false },
      { hit: false, first: false },
    ]);
  });
});
