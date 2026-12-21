import { Link } from "@tanstack/react-router";
import type { SpecSubscription } from "@/api";
import { useSpecDecisions, useSpecPage, useSpecTasks } from "@/api";
import { STATUS_LABEL } from "../specifications/spec";
import { plural } from "./lib/format";

function OneSpec({ name }: { name: string }) {
  const page = useSpecPage(name).data;
  const tasks = useSpecTasks({ spec: name }).data ?? [];
  const open = (useSpecDecisions(name).data ?? []).filter((d) => d.state === "open").length;
  const counts = new Map<string, number>();
  for (const t of tasks) counts.set(t.status, (counts.get(t.status) ?? 0) + 1);

  return (
    <section className="session-spec" aria-label={name}>
      <h2 className="type-title-small">{name}</h2>
      {page && (
        <p className="type-body-medium">
          {page.spec.title}, {STATUS_LABEL[page.spec.status]}
        </p>
      )}
      <p className="type-body-medium">
        {tasks.length === 0 ? "No tasks" : [...counts].map(([status, n]) => `${n} ${status.replace("_", " ")}`).join(", ")}
      </p>
      <p className="type-body-medium">{open === 0 ? "No open decisions" : plural(open, "open decision")}</p>
      <Link to="/specifications/$spec" params={{ spec: name }}>
        Open the spec
      </Link>
    </section>
  );
}

export function SessionSpec({ specs }: { specs: SpecSubscription[] }) {
  return (
    <div className="session-specs">
      {[...new Set(specs.map((s) => s.spec))].map((name) => (
        <OneSpec key={name} name={name} />
      ))}
    </div>
  );
}
