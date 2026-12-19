import { useNavigate } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import { useSpecGraphStyle } from "@/api";
import type { SpecPage } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Anchor } from "@/features/rag/Related";
import { Graph, Isolate, Select } from "@/ui";
import type { GraphEdge, GraphNode } from "@/ui";
import { specHref } from "./board";
import "./specifications.css";

export const nodeHref = (url: string): string => (url.startsWith("/tasks/") ? `/specifications${url}` : specHref(url.replace(/^\/specs\//, "")));

const DIRECTIONS = [
  { value: "LR", label: "Left to right" },
  { value: "TB", label: "Top to bottom" },
];

export function SpecGraph({ page }: { page: SpecPage }) {
  const navigate = useNavigate();
  const style = useSpecGraphStyle();
  const [rankDir, setRankDir] = useState<"LR" | "TB">("LR");
  const nodes = useMemo(
    (): GraphNode[] =>
      page.graph.nodes.map((n) => ({
        id: n.id,
        label: n.label,
        slot: n.slot,
        progress: n.total > 0 ? (n.done * 100) / n.total : undefined,
        classes: n.classes,
        data: { url: n.url },
      })),
    [page.graph.nodes],
  );
  const edges = useMemo(
    (): GraphEdge[] =>
      page.graph.edges.map((e) => ({
        id: e.id,
        source: e.source,
        target: e.target,
        label: e.label,
        classes: e.label === "depends_on" ? ["dep", ...(e.open ? ["open"] : [])] : [],
      })),
    [page.graph.edges],
  );
  const open = (id: string) => {
    const n = page.graph.nodes.find((x) => x.id === id);
    if (n) void navigate({ href: nodeHref(n.url) });
  };
  return (
    <div className="spc-panel">
      <Select label="Rank direction" value={rankDir} onChange={(v) => setRankDir(v as "LR" | "TB")} options={DIRECTIONS} />
      <QueryGate query={style} what="The graph style did not load">
        {(s) => <Graph nodes={nodes} edges={edges} style={s} rankDir={rankDir} label="Specification graph" onOpen={open} />}
      </QueryGate>
      <table className="spc-table type-body-medium" aria-label="Nodes">
        <thead>
          <tr>
            <th scope="col">Name</th>
            <th scope="col">Kind</th>
            <th scope="col">Status</th>
            <th scope="col">Progress</th>
            <th scope="col">Blocked by</th>
          </tr>
        </thead>
        <tbody>
          {page.nodes.map((n) => {
            const url = page.graph.nodes.find((g) => g.id === n.ref)?.url;
            return (
              <tr key={n.ref}>
                <th scope="row">
                  {url ? <Anchor to={nodeHref(url)}>{n.ref}</Anchor> : n.ref} <Isolate>{n.title}</Isolate>
                </th>
                <td>{n.kind || (n.ref.startsWith("S-") ? "spec" : "task")}</td>
                <td>{n.status}</td>
                <td>{`${n.done} of ${n.total}`}</td>
                <td>{n.blockedBy.join(", ")}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
