import { useState } from "react";
import {
  usePublishSkill,
  useSkillChanges,
  useSkillDraft,
  useSkillsRoles,
} from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Isolate, Switch, TextField, useSnackbar } from "@/ui";
import "./skills.css";

function PathList({ label, paths }: { label: string; paths: string[] }) {
  if (paths.length === 0) return null;
  return (
    <>
      <dt>{label}</dt>
      <dd>
        {paths.map((p) => (
          <div key={p}>
            <Isolate>{p}</Isolate>
          </div>
        ))}
      </dd>
    </>
  );
}

export function ChangesTab({ name }: { name: string }) {
  const snackbar = useSnackbar();
  const { admin } = useSkillsRoles();
  const changes = useSkillChanges(name);
  const draft = useSkillDraft(name);
  const publish = usePublishSkill(name);
  const [note, setNote] = useState("");
  const [override, setOverride] = useState(false);
  return (
    <QueryGate query={changes} what="The changes did not load">
      {(c) => (
        <>
          <div data-testid="skill-changes" className="skl-panel">
            <p className="type-body-medium">{`Compared with ${c.version > 0 ? `version ${c.version}` : "nothing: it was never published"}.`}</p>
            <dl className="skl-facts type-body-medium">
              <PathList label="Added files" paths={c.added} />
              <PathList label="Removed files" paths={c.removed} />
              <PathList label="Edited files" paths={c.edited} />
              <PathList
                label="Changed fields"
                paths={c.fields.map((f) => `${f.field}: ${f.from} -> ${f.to}`)}
              />
              <PathList
                label="Mentioned but unpublished"
                paths={c.unpublished}
              />
              <PathList
                label="Findings"
                paths={c.findings.map((f) => `${f.file}:${f.line} ${f.kind}`)}
              />
            </dl>
            {c.diff ? (
              <pre
                className="skl-md type-body-small"
                aria-label="SKILL.md diff"
              >
                {c.diff}
              </pre>
            ) : (
              <p className="type-body-medium skl-muted">
                SKILL.md is the same as the published text.
              </p>
            )}
          </div>
          <div className="skl-form">
            <TextField
              label="Version note"
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
            {admin && (
              <Switch
                label="Publish over the check"
                checked={override}
                onChange={setOverride}
              />
            )}
            <div>
              <Button
                variant="filled"
                disabled={publish.isPending || !draft.data}
                onClick={() =>
                  draft.data &&
                  publish.mutate(
                    {
                      draftRev: draft.data.draftRev,
                      note: note.trim(),
                      override,
                    },
                    {
                      onSuccess: () => {
                        setNote("");
                        setOverride(false);
                        snackbar.show({ message: "Published" });
                      },
                      onError: (e) => snackbar.show({ message: e.message }),
                    },
                  )
                }
              >
                Publish
              </Button>
            </div>
          </div>
        </>
      )}
    </QueryGate>
  );
}
