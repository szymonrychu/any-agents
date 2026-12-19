import { useState } from "react";
import { useDeletedSkills, useSkillsRoles, useUndeleteSkill } from "@/api";
import type { DeletedSkill } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Dialog, Isolate, TextField, useSnackbar } from "@/ui";
import "./skills.css";

function RestoreDialog({
  skill,
  onClose,
}: {
  skill: DeletedSkill;
  onClose: () => void;
}) {
  const snackbar = useSnackbar();
  const restore = useUndeleteSkill();
  const [name, setName] = useState(skill.name);
  const [category, setCategory] = useState(skill.category);
  return (
    <Dialog
      open
      onClose={onClose}
      title={`Restore ${skill.name}`}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={restore.isPending}>
            Cancel
          </Button>
          <Button
            variant="filled"
            disabled={
              restore.isPending || name.trim() === "" || category.trim() === ""
            }
            onClick={() =>
              restore.mutate(
                { id: skill.id, name: name.trim(), category: category.trim() },
                {
                  onSuccess: onClose,
                  onError: (e) => snackbar.show({ message: e.message }),
                },
              )
            }
          >
            Restore skill
          </Button>
        </>
      }
    >
      <div className="skl-form">
        <TextField
          label="Name"
          helper="Change it when another skill has taken the name."
          value={name}
          onChange={(e) => setName(e.target.value)}
          autoComplete="off"
          spellCheck={false}
        />
        <TextField
          label="Category"
          value={category}
          onChange={(e) => setCategory(e.target.value)}
          autoComplete="off"
          spellCheck={false}
        />
      </div>
    </Dialog>
  );
}

export function DeletedPage() {
  const query = useDeletedSkills();
  const { admin } = useSkillsRoles();
  const [restoring, setRestoring] = useState<DeletedSkill | null>(null);
  return (
    <QueryGate query={query} what="The deleted skills did not load">
      {(skills) =>
        skills.length === 0 ? (
          <p className="type-body-medium skl-muted skl-pad">
            No deleted skills.
          </p>
        ) : (
          <>
            <ul
              className="skl-rows type-body-medium skl-pad"
              aria-label="Deleted skills"
            >
              {skills.map((s) => (
                <li key={s.id}>
                  <Isolate>{s.name}</Isolate>{" "}
                  <span className="skl-muted">{`${s.category}, version ${s.version}, deleted ${s.deletedAt} by ${s.by}`}</span>
                  {admin && (
                    <Button variant="text" onClick={() => setRestoring(s)}>
                      {`Restore ${s.name}`}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
            {restoring && (
              <RestoreDialog
                skill={restoring}
                onClose={() => setRestoring(null)}
              />
            )}
          </>
        )
      }
    </QueryGate>
  );
}
