import { useNavigate } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import { useSkillsGraph, useSkillsGraphStyle, useSkillsRoles } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Anchor } from "@/features/rag/Related";
import { Button, Dialog, Graph, Isolate, Switch } from "@/ui";
import type { GraphEdge, GraphNode } from "@/ui";
import "./skills.css";

const skillHref = (name: string) => `/skills/${encodeURIComponent(name)}`;

export function GraphPage() {
  const navigate = useNavigate();
  const { write } = useSkillsRoles();
  const [drafts, setDrafts] = useState(false);
  const [selected, setSelected] = useState<string | null>(null);
  const graph = useSkillsGraph(write && drafts);
  const style = useSkillsGraphStyle();
  const nodes = useMemo(
    (): GraphNode[] => (graph.data?.nodes ?? []).map((n) => ({ id: n.id, label: n.label, slot: n.slot, group: n.category, data: { published: n.published, changed: n.changed } })),
    [graph.data],
  );
  const edges = useMemo((): GraphEdge[] => (graph.data?.edges ?? []).map((e) => ({ id: e.id, source: e.source, target: e.target })), [graph.data]);
  const node = graph.data?.nodes.find((n) => n.id === selected);
  return (
    <div className="skl-panel">
      {write && (
        <div className="skl-pad">
          <Switch label="Show drafts" checked={drafts} onChange={setDrafts} />
        </div>
      )}
      <QueryGate query={graph} what="The graph did not load">
        {(g) =>
          g.nodes.length === 0 ? (
            <p className="type-body-medium skl-muted skl-pad">Nothing to draw.</p>
          ) : (
            <QueryGate query={style} what="The graph style did not load">
              {(s) => <Graph nodes={nodes} edges={edges} style={s} label="Skills graph" onSelect={setSelected} onOpen={(id) => void navigate({ href: skillHref(id) })} />}
            </QueryGate>
          )
        }
      </QueryGate>
      <Dialog
        open={node != null}
        onClose={() => setSelected(null)}
        title="Skill preview"
        className="skl-preview-dialog"
        actions={
          <Button variant="text" onClick={() => setSelected(null)}>
            Close
          </Button>
        }
      >
        {node && (
          <aside className="skl-preview" aria-label="Skill preview" data-testid="skills-graph-preview">
            <h2 className="type-title-small">
              <Isolate>{node.label}</Isolate>
            </h2>
            <p className="type-body-medium skl-muted">{node.category}</p>
            <p className="type-body-medium">
              <Isolate>{node.description}</Isolate>
            </p>
            <Anchor to={skillHref(node.id)}>Open skill</Anchor>
          </aside>
        )}
      </Dialog>
    </div>
  );
}
