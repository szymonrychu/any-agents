import { useRef, useState } from "react";
import { useDeleteSkillFile, usePutSkillFile, useSkillDraft } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { ConfirmDelete } from "@/features/rag/collections";
import {
  Button,
  IconButton,
  Isolate,
  Switch,
  TextField,
  useSnackbar,
} from "@/ui";
import "./skills.css";

export function DraftFiles({ name }: { name: string }) {
  const snackbar = useSnackbar();
  const draft = useSkillDraft(name);
  const put = usePutSkillFile(name);
  const remove = useDeleteSkillFile(name);
  const picker = useRef<HTMLInputElement>(null);
  const [path, setPath] = useState("");
  const [executable, setExecutable] = useState(false);
  const [asking, setAsking] = useState<string | null>(null);
  const fail = (e: Error) => snackbar.show({ message: e.message });
  return (
    <QueryGate query={draft} what="The draft files did not load">
      {(d) => (
        <section className="skl-panel" aria-labelledby="skl-draft-files">
          <h2 id="skl-draft-files" className="type-title-small">
            Draft files
          </h2>
          {d.files.length === 0 ? (
            <p className="type-body-medium skl-muted">
              The draft has no files.
            </p>
          ) : (
            <ul className="skl-rows type-body-medium" aria-label="Draft files">
              {d.files.map((f) => (
                <li key={f.path}>
                  <Isolate>{f.path}</Isolate>{" "}
                  <span className="skl-muted">{`${f.size} bytes${f.executable ? ", executable" : ""}`}</span>
                  <IconButton
                    icon="delete"
                    label={`Delete ${f.path}`}
                    onClick={() => setAsking(f.path)}
                  />
                </li>
              ))}
            </ul>
          )}
          <div className="skl-form">
            <TextField
              label="File path"
              helper="Where the file goes in the skill. Leave empty to use the name of the file."
              value={path}
              onChange={(e) => setPath(e.target.value)}
              autoComplete="off"
              autoCapitalize="off"
              spellCheck={false}
            />
            <Switch
              label="Executable"
              checked={executable}
              onChange={setExecutable}
            />
            <div>
              <Button
                variant="tonal"
                icon="upload"
                disabled={put.isPending}
                onClick={() => picker.current?.click()}
              >
                Upload file
              </Button>
              <input
                ref={picker}
                type="file"
                aria-label="Upload file"
                className="visually-hidden"
                tabIndex={-1}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (!file) return;
                  put.mutate(
                    {
                      path: path.trim() || file.name,
                      file,
                      executable,
                      draftRev: d.draftRev,
                    },
                    { onSuccess: () => setPath(""), onError: fail },
                  );
                }}
              />
            </div>
          </div>
          <ConfirmDelete
            open={asking !== null}
            title={`Delete ${asking ?? ""}?`}
            pending={remove.isPending}
            onClose={() => setAsking(null)}
            onConfirm={() =>
              asking !== null &&
              remove.mutate(
                { path: asking, draftRev: d.draftRev },
                {
                  onSuccess: () => setAsking(null),
                  onError: (e) => {
                    setAsking(null);
                    fail(e);
                  },
                },
              )
            }
          >
            <p>
              The file is removed from the draft. The published version keeps
              it.
            </p>
          </ConfirmDelete>
        </section>
      )}
    </QueryGate>
  );
}
