import { useState } from "react";
import { useImportSkills, useScanSkillRepo } from "@/api";
import type { RepoImport, RepoScan, RepoScanInput } from "@/api";
import { useSkillCategories } from "@/api";
import { Banner, Button, Dialog, Isolate, Select, TextField } from "@/ui";
import { Anchor } from "@/features/rag/Related";
import { ImportList } from "./ImportList";
import { defaultCategoryMode, importInput, importRows, needsRename, renameCount } from "./model";
import { skillHref } from "./skill";
import type { CategoryMode, Pick } from "./model";

const OUTCOMES = ["imported", "updated", "unchanged", "refused"] as const;

function ImportResults({ done, onAgain }: { done: RepoImport; onAgain: () => void }) {
  return (
    <div className="skl-scan" data-testid="import-result">
      <p className="type-body-medium">
        {OUTCOMES.map((o) => ({ o, n: done.results.filter((r) => r.result === o).length }))
          .filter(({ n }) => n > 0)
          .map(({ o, n }) => `${o[0]!.toUpperCase()}${o.slice(1)} ${n}`)
          .join(", ")}
      </p>
      <ul className="skl-rows type-body-medium">
        {done.results.map((r) => (
          <li key={r.path}>
            {r.result === "refused" ? (
              <>
                <Isolate>{r.path}</Isolate> <span className="skl-muted">{r.reason}</span>
              </>
            ) : (
              <Anchor to={skillHref(r.skill)}>{r.skill}</Anchor>
            )}
          </li>
        ))}
      </ul>
      <div>
        <Button variant="tonal" onClick={onAgain}>
          Scan again
        </Button>
      </div>
    </div>
  );
}

export function ImportDialog({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const [source, setSource] = useState<RepoScanInput>({
    repo: "",
    version: "main",
    folder: "",
  });
  const [editing, setEditing] = useState(false);
  const [choice, setChoice] = useState<string | null>(null);
  const [fresh, setFresh] = useState("");
  const [picks, setPicks] = useState<ReadonlyMap<string, Pick>>(new Map());
  const categories = useSkillCategories().data ?? [];
  const scan = useScanSkillRepo();
  const run = useImportSkills();
  const found: RepoScan | undefined = scan.data;
  const done: RepoImport | undefined = run.data;
  const startScan = () => scan.mutate(source, { onSuccess: () => setEditing(false) });
  const set = (patch: Partial<RepoScanInput>) => {
    scan.reset();
    run.reset();
    setPicks(new Map());
    setChoice(null);
    setSource((s) => ({ ...s, ...patch }));
  };
  const toggle = (paths: string[], on: boolean) =>
    setPicks((m) => {
      const next = new Map(m);
      paths.forEach((p) => (on ? next.set(p, m.get(p) ?? { rename: "" }) : next.delete(p)));
      return next;
    });
  const rename = (path: string, name: string) => setPicks((m) => new Map(m).set(path, { rename: name }));
  const [reveal, setReveal] = useState<{ path: string } | null>(null);
  const rows = found ? importRows(found, picks) : [];
  const renames = needsRename(rows, picks);
  const todo = renameCount(rows, picks);
  const picked = choice ?? (found ? defaultCategoryMode(found).kind : "proposed");
  const mode: CategoryMode =
    picked === "plugin" ? { kind: "plugin" } : picked === "proposed" ? { kind: "proposed" } : { kind: "named", name: picked === "new" ? fresh.trim() : picked.slice(2) };
  const error = run.error ?? scan.error;

  return (
    <Dialog
      open={open}
      onClose={onClose}
      className="skl-import"
      title="Import skills"
      actions={
        <div className="skl-import__actions">
          <Button variant="text" onClick={onClose}>
            Close
          </Button>
          {!done && found && picks.size > 0 && <span className="type-body-medium">{picks.size} selected</span>}
          {!done && renames.length > 0 && (
            <Button variant="text" className="skl-import__why" data-testid="import-why" onClick={() => setReveal({ path: renames[0]!.skill.path })}>
              {`Rename ${todo} ${todo === 1 ? "duplicate" : "duplicates"} to import`}
            </Button>
          )}
          {!done && (
            <Button
              variant="filled"
              disabled={!found || picks.size === 0 || renames.length > 0 || run.isPending}
              onClick={() => found && run.mutate(importInput(found, picks, mode))}
            >
              {picks.size > 0 ? `Import ${picks.size}` : "Import"}
            </Button>
          )}
        </div>
      }
    >
      <form
        className="skl-scan"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          startScan();
        }}
      >
        {error && (
          <Banner tone="error" title="Could not do that">
            {error.message}
          </Banner>
        )}
        {(!found || editing) && (
          <>
        <TextField
          label="Repository"
          value={source.repo}
          onChange={(e) => set({ repo: e.target.value })}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          helper="owner/name of a public GitHub repository."
        />
        <TextField
          label="Version"
          value={source.version}
          onChange={(e) => set({ version: e.target.value })}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          helper="A branch, tag or commit. It is pinned to the commit it names now."
        />
        <TextField
          label="Folder"
          value={source.folder}
          onChange={(e) => set({ folder: e.target.value })}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          helper="Scan only this folder. Leave empty for the whole repository."
        />
        <div>
          <Button
            variant="tonal"
            icon="search"
            disabled={scan.isPending || source.repo.trim() === ""}
            onClick={startScan}
          >
            Scan
          </Button>
        </div>
          </>
        )}
        {found && !done && (
          <div data-testid="scan-result" className={`skl-scan skl-result${editing ? "" : " skl-result--fit"}`}>
            <div className="skl-summary">
              <p className="type-body-medium">
                {found.skills.length} {found.skills.length === 1 ? "skill" : "skills"} found in <Isolate>{found.repo}</Isolate> at <Isolate>{found.version}</Isolate>,{" "}
                <a className="skl-mono" href={`https://github.com/${found.repo}/tree/${found.sha}`} target="_blank" rel="noreferrer">
                  commit {found.sha.slice(0, 7)}
                </a>
              </p>
              {!editing && (
                <Button variant="text" onClick={() => setEditing(true)}>
                  Change
                </Button>
              )}
              <Select
                label="Category"
                value={picked}
                onChange={setChoice}
                options={[
                  { value: "proposed", label: "Proposed by the repository" },
                  { value: "plugin", label: "Plugin folder" },
                  ...categories.map((c) => ({ value: `c:${c.name}`, label: c.name })),
                  { value: "new", label: "New category..." },
                ]}
              />
            </div>
            {found.problems.length > 0 && (
              <Banner tone="warning">
                {found.problems.map((p) => (
                  <span key={p}>{p} </span>
                ))}
              </Banner>
            )}
            {picked === "new" && <TextField label="New category" value={fresh} onChange={(e) => setFresh(e.target.value)} autoComplete="off" spellCheck={false} />}
            <ImportList key={found.sha} scan={found} rows={rows} picks={picks} onToggle={toggle} onRename={rename} onClear={() => setPicks(new Map())} reveal={reveal} onRevealed={() => setReveal(null)} />
          </div>
        )}
      </form>
      {done && <ImportResults done={done} onAgain={() => { run.reset(); setPicks(new Map()); startScan(); }} />}
    </Dialog>
  );
}
