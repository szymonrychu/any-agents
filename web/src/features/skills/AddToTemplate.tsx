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
  const full = useQueries({ queries: agents.map((a) => ({ queryKey: keys.configObject("agents", a.namespace, a.name), queryFn: () => api.getConfigObject("agents", a.namespace, a.name), enabled: open })) });
  const targets: Target[] = [
    ...templates.map((t): Target => ({ key: `agenttemplate/${t.name}`, kind: "agenttemplate", name: t.name, label: t.name, resourceVersion: t.resourceVersion })),
    ...agents.flatMap((a, i): Target[] => {
      const inline = (full[i]?.data?.object.spec as { template?: { inline?: unknown } } | undefined)?.template?.inline;
      return inline ? [{ key: `agent/${a.name}`, kind: "agent", name: a.name, label: `${a.name} (inline template)`, resourceVersion: a.resourceVersion }] : [];
    }),
  ];
  const [chosen, setChosen] = useState<string[]>([]);
  const [results, setResults] = useState<Outcome[] | null>(null);
  const [busy, setBusy] = useState(false);
  const members = closure.data ?? [];
  const extra = members.filter((m) => !m.requested);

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
            <Button variant="filled" disabled={busy || chosen.length === 0 || members.length === 0} onClick={() => void submit()}>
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
          <p className="type-body-medium">{members.length > 0 ? `Adds ${members.length} skill${members.length === 1 ? "" : "s"}: ${members.map((m) => m.name).join(", ")}` : names.length === 1 ? `Adds ${names[0]}.` : `Adds ${names.length} skills.`}</p>
          {closure.error && (
            <Banner tone="error" title="The dependencies could not be resolved">
              {closure.error.message}
            </Banner>
          )}
          {extra.length > 0 && (
            <div className="type-body-medium" aria-live="polite">
              {extra.map((m) => (
                <p key={m.name}>{`also adds ${m.name} (needed by ${m.requiredBy.join(", ")})`}</p>
              ))}
            </div>
          )}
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
