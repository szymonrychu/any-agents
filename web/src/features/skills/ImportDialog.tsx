import { useState } from "react";
import { useImportSkills, useScanSkillRepo } from "@/api";
import type { RepoImport, RepoScan, RepoScanInput } from "@/api";
import { Banner, Button, Checkbox, Dialog, Isolate, TextField } from "@/ui";
import { AddToTemplate } from "./AddToTemplate";
import { importInput, importRows, importedEntries } from "./model";

export function ImportDialog({ open, onClose, canTemplate }: { open: boolean; onClose: () => void; canTemplate: boolean }) {
  const [source, setSource] = useState<RepoScanInput>({ repo: "", version: "main", folder: "" });
  const [category, setCategory] = useState("");
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const [placing, setPlacing] = useState(false);
  const scan = useScanSkillRepo();
  const run = useImportSkills();
  const found: RepoScan | undefined = scan.data;
  const done: RepoImport | undefined = run.data;
  const set = (patch: Partial<RepoScanInput>) => {
    scan.reset();
    run.reset();
    setChosen(new Set());
    setSource((s) => ({ ...s, ...patch }));
  };
  const toggle = (path: string, on: boolean) => setChosen((c) => new Set(on ? [...c, path] : [...c].filter((p) => p !== path)));
  const error = run.error ?? scan.error;
  const entries = found && done ? importedEntries(found, done) : [];

  return (
    <>
      <Dialog
        open={open}
        onClose={onClose}
        title="Import skills"
        actions={
          <>
            <Button variant="text" onClick={onClose}>
              Close
            </Button>
            {done ? (
              canTemplate && (
                <Button variant="filled" disabled={entries.length === 0} onClick={() => setPlacing(true)}>
                  Add imported to template
                </Button>
              )
            ) : (
              <Button variant="filled" disabled={!found || chosen.size === 0 || run.isPending} onClick={() => found && run.mutate(importInput(found, chosen, category))}>
                Import
              </Button>
            )}
          </>
        }
      >
        <form
          className="skl-scan"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            scan.mutate(source);
          }}
        >
          {error && (
            <Banner tone="error" title="Could not do that">
              {error.message}
            </Banner>
          )}
          <TextField label="Repository" value={source.repo} onChange={(e) => set({ repo: e.target.value })} autoComplete="off" autoCapitalize="off" spellCheck={false} helper="owner/name of a public GitHub repository." />
          <TextField label="Version" value={source.version} onChange={(e) => set({ version: e.target.value })} autoComplete="off" autoCapitalize="off" spellCheck={false} helper="A branch, tag or commit. It is pinned to the commit it names now." />
          <TextField label="Folder" value={source.folder} onChange={(e) => set({ folder: e.target.value })} autoComplete="off" autoCapitalize="off" spellCheck={false} helper="Scan only this folder. Leave empty for the whole repository." />
          <div>
            <Button variant="tonal" icon="search" disabled={scan.isPending || source.repo.trim() === ""} onClick={() => scan.mutate(source)}>
              Scan
            </Button>
          </div>
          {found && (
            <div data-testid="scan-result">
              <p className="type-body-medium skl-mono">{found.sha}</p>
              {found.problems.map((p) => (
                <p key={p} className="type-body-medium">
                  {p}
                </p>
              ))}
              <TextField label="Category for new skills" value={category} onChange={(e) => setCategory(e.target.value)} autoComplete="off" spellCheck={false} />
              {importRows(found).map(({ skill, selectable, reason }) => (
                <div key={skill.path} className="skl-row">
                  <Checkbox label={skill.name} checked={chosen.has(skill.path)} disabled={!selectable || !!done} onChange={(on) => toggle(skill.path, on)} />
                  <p className="type-body-small skl-muted">
                    <Isolate>{reason || skill.description}</Isolate>
                  </p>
                </div>
              ))}
            </div>
          )}
          {done && (
            <ul className="type-body-medium" data-testid="import-result">
              {done.results.map((r) => (
                <li key={r.path}>
                  <Isolate>{r.skill || r.path}</Isolate>: {r.result}
                  {r.reason ? `, ${r.reason}` : ""}
                </li>
              ))}
            </ul>
          )}
        </form>
      </Dialog>
      <AddToTemplate entries={entries} open={placing} onClose={() => setPlacing(false)} />
    </>
  );
}
