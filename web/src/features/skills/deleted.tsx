import { useDeletedSkills } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Isolate } from "@/ui";
import "./skills.css";

export function DeletedPage() {
  const query = useDeletedSkills();
  return (
    <QueryGate query={query} what="The deleted skills did not load">
      {(skills) =>
        skills.length === 0 ? (
          <p className="type-body-medium skl-muted skl-pad">No deleted skills.</p>
        ) : (
          <ul className="skl-rows type-body-medium skl-pad" aria-label="Deleted skills">
            {skills.map((s) => (
              <li key={s.id}>
                <Isolate>{s.name}</Isolate> <span className="skl-muted">{`${s.category}, version ${s.version}, deleted ${s.deletedAt} by ${s.by}`}</span>
              </li>
            ))}
          </ul>
        )
      }
    </QueryGate>
  );
}
