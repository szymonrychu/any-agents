import { useQueries } from "@tanstack/react-query";
import { useState } from "react";
import { keys, useAddTemplateSkills, useApi, useConfigObjects, useSkillsClosure } from "@/api";
import type { TemplateSkillsResult } from "@/api";
import { Banner, Button, Checkbox, Dialog } from "@/ui";
import "./skills.css";

interface Target {
  key: string;
  kind: "agenttemplate" | "agent";
  name: string;
  label: string;
  resourceVersion: string;
  tools: unknown;
}

function isBound(tools: unknown, tool: string): boolean {
  const [server = "", name = ""] = tool.split("/");
  let listed: string[] | null | undefined;
  for (const t of Array.isArray(tools) ? tools : []) {
    const mcp = (t as { mcp?: { server?: { name?: string }; tools?: string[] } } | null)?.mcp;
    if (mcp?.server?.name !== server) continue;
    if (!mcp.tools || mcp.tools.length === 0) return true;
    listed = [...(listed ?? []), ...mcp.tools];
  }
  return !!listed && listed.includes(name);
}

interface Outcome {
  target: Target;
  lines: string[];
}

const lineOf = (r: TemplateSkillsResult): string[] => [
  r.added.length > 0 ? `added ${r.added.map((a) => a.name).join(", ")}` : "nothing to add",
  ...(r.already.length > 0 ? [`already had ${r.already.join(", ")}`] : []),
  ...r.unboundTools.map((u) => `${u.skill}: ${u.tools.join(", ")} not bound`),
];

export function AddToTemplate({ names, open, onClose }: { names: string[]; open: boolean; onClose: () => void }) {
  const api = useApi();
  const add = useAddTemplateSkills();
  const closure = useSkillsClosure(open ? names : []);
  const templates = (useConfigObjects("agenttemplates").data ?? []).filter((t) => t.managedBy.writable);
  const agents = (useConfigObjects("agents").data ?? []).filter((t) => t.managedBy.writable);
  const read = (kind: "agenttemplates" | "agents", list: { namespace: string; name: string }[]) =>
    list.map((o) => ({ queryKey: keys.configObject(kind, o.namespace, o.name), queryFn: () => api.getConfigObject(kind, o.namespace, o.name), enabled: open }));
  const fullTemplates = useQueries({ queries: read("agenttemplates", templates) });
  const fullAgents = useQueries({ queries: read("agents", agents) });
  const targets: Target[] = [
    ...templates.map((t, i): Target => ({ key: `agenttemplate/${t.name}`, kind: "agenttemplate", name: t.name, label: t.name, resourceVersion: t.resourceVersion, tools: (fullTemplates[i]?.data?.object.spec as { tools?: unknown } | undefined)?.tools })),
    ...agents.flatMap((a, i): Target[] => {
      const inline = (fullAgents[i]?.data?.object.spec as { template?: { inline?: { tools?: unknown } } } | undefined)?.template?.inline;
      return inline ? [{ key: `agent/${a.name}`, kind: "agent", name: a.name, label: `${a.name} (inline template)`, resourceVersion: a.resourceVersion, tools: inline.tools }] : [];
    }),
  ];
  const [chosen, setChosen] = useState<string[]>([]);
  const [results, setResults] = useState<Outcome[] | null>(null);
  const [busy, setBusy] = useState(false);
  const members = closure.data ?? [];
  const extra = members.filter((m) => !m.requested);
  const unexported = members.filter((m) => !m.artifact);
  const warnings = targets
    .filter((t) => chosen.includes(t.key))
    .flatMap((t) => members.flatMap((m) => m.tools.filter((tool) => !isBound(t.tools, tool)).map((tool) => ({ key: `${t.key}/${m.name}/${tool}`, text: `${t.name}: ${m.name}: ${tool} is not bound by this template` }))));

  const submit = async () => {
    setBusy(true);
    const out: Outcome[] = [];
    for (const target of targets.filter((t) => chosen.includes(t.key))) {
      try {
        const r = await add.mutateAsync({ kind: target.kind, name: target.name, skills: names, resourceVersion: target.resourceVersion });
        out.push({ target, lines: lineOf(r) });
      } catch (e) {
        out.push({ target, lines: [e instanceof Error ? e.message : "Something went wrong."] });
      }
    }
    setResults(out);
    setBusy(false);
  };

  const close = () => {
    setChosen([]);
    setResults(null);
    onClose();
  };

  return (
    <Dialog
      open={open}
      onClose={close}
      title="Add to templates"
      actions={
        results ? (
          <Button variant="filled" onClick={close}>
            Close
          </Button>
        ) : (
          <>
            <Button variant="text" onClick={close}>
              Cancel
            </Button>
            <Button variant="filled" disabled={busy || chosen.length === 0 || members.length === 0 || unexported.length > 0} onClick={() => void submit()}>
              Add
            </Button>
          </>
        )
      }
    >
      {results ? (
        <ul className="skl-rows type-body-medium" aria-label="Results">
          {results.map((r) => (
            <li key={r.target.key}>{`${r.target.name}: ${r.lines.join("; ")}`}</li>
          ))}
        </ul>
      ) : (
        <>
          <p className="type-body-medium">
            {members.length === 0
              ? names.length === 1
                ? `Adds ${names[0]}.`
                : `Adds ${names.length} skills.`
              : `Adds ${members.length} skill${members.length === 1 ? "" : "s"}: ${members.filter((m) => m.requested).map((m) => m.name).join(", ")}${extra.length > 0 ? `; also adds ${extra.map((m) => `${m.name} (needed by ${m.requiredBy.join(", ")})`).join(", ")}` : ""}`}
          </p>
          {closure.error && (
            <Banner tone="error" title="The dependencies could not be resolved">
              {closure.error.message}
            </Banner>
          )}
          {unexported.map((m) => (
            <p key={m.name} className="type-body-medium" role="alert">{`bundle not exported yet: ${m.name}`}</p>
          ))}
          {warnings.map((w) => (
            <p key={w.key} className="type-body-medium">
              {w.text}
            </p>
          ))}
          <div role="group" aria-label="Targets" className="skl-targets">
            {targets.length === 0 && <p className="type-body-medium">No template here may be changed by this console.</p>}
            {targets.map((t) => (
              <Checkbox key={t.key} label={t.label} checked={chosen.includes(t.key)} onChange={(on) => setChosen((c) => (on ? [...c, t.key] : c.filter((k) => k !== t.key)))} />
            ))}
          </div>
        </>
      )}
    </Dialog>
  );
}
