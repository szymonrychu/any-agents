import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { RepoScan } from "@/api";
import { Anchor } from "@/features/rag/Related";
import { Button, Checkbox, IconButton, Isolate, SearchField, TextField } from "@/ui";
import { importGroups } from "./model";
import type { ImportRow, Pick } from "./model";
import { skillHref } from "./skill";

function Description({ text }: { text: string }) {
  const el = useRef<HTMLParagraphElement>(null);
  const [open, setOpen] = useState(false);
  const [clipped, setClipped] = useState(false);
  useLayoutEffect(() => {
    const node = el.current;
    if (!node || open) return;
    const measure = () => setClipped(node.scrollWidth > node.clientWidth);
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(node);
    return () => watch.disconnect();
  }, [text, open]);
  return (
    <div className="skl-irow__text">
      <p ref={el} className={`skl-irow__desc type-body-small${open ? " skl-irow__desc--open" : ""}`}>
        <Isolate>{text}</Isolate>
      </p>
      {(clipped || open) && (
        <Button variant="text" size="extra-small" onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? "less" : "more"}
        </Button>
      )}
    </div>
  );
}

export function ImportList({
  scan,
  rows,
  picks,
  onToggle,
  onRename,
  onClear,
  reveal,
  onRevealed,
}: {
  scan: RepoScan;
  rows: ImportRow[];
  picks: ReadonlyMap<string, Pick>;
  onToggle: (paths: string[], on: boolean) => void;
  onRename: (path: string, name: string) => void;
  onClear: () => void;
  reveal: { path: string } | null;
  onRevealed: () => void;
}) {
  const [q, setQ] = useState("");
  const term = q.trim().toLowerCase();
  const shown = term ? rows.filter((r) => `${r.skill.name} ${r.skill.description} ${r.skill.path}`.toLowerCase().includes(term)) : rows;
  const groups = importGroups(shown);
  const [open, setOpen] = useState<ReadonlySet<string>>(() => (importGroups(rows).length < 2 ? new Set(rows.map((r) => r.group)) : new Set()));
  const flip = (folder: string) => setOpen((o) => new Set(o.has(folder) ? [...o].filter((f) => f !== folder) : [...o, folder]));
  useEffect(() => {
    if (!reveal) return;
    const frame = requestAnimationFrame(() => {
      const node = document.querySelector(`.skl-irow[data-path="${CSS.escape(reveal.path)}"]`);
      node?.scrollIntoView({ block: "center" });
      const group = rows.find((r) => r.skill.path === reveal.path)?.group;
      if (group !== undefined) setOpen((o) => new Set(o).add(group));
      onRevealed();
    });
    return () => cancelAnimationFrame(frame);
  }, [reveal, rows, onRevealed]);
  const revealed = reveal ? rows.find((r) => r.skill.path === reveal.path)?.group : undefined;
  const free = shown.filter((r) => r.selectable).map((r) => r.skill.path);

  return (
    <div className="skl-list">
      <div className="skl-list__tools">
        <SearchField label="Search skills" value={q} onChange={setQ} />
        <Button variant="text" disabled={free.length === 0} onClick={() => onToggle(free, true)}>
          Select all shown
        </Button>
        <Button variant="text" disabled={picks.size === 0} onClick={onClear}>
          Clear
        </Button>
      </div>
      <div className="skl-list__rows">
      {groups.map((g) => {
        const label = g.folder === "" ? scan.repo : g.folder;
        const paths = g.rows.filter((r) => r.selectable).map((r) => r.skill.path);
        const on = paths.filter((p) => picks.has(p)).length;
        const expanded = term !== "" || open.has(g.folder) || revealed === g.folder;
        return (
          <section key={g.folder} className="skl-group" role="group" aria-label={label}>
            <div className="skl-group__head">
              <IconButton
                icon={expanded ? "expand_more" : "chevron_right"}
                label={`${expanded ? "Collapse" : "Expand"} ${label}`}
                aria-expanded={expanded}
                onClick={() => flip(g.folder)}
              />
              <Checkbox
                label={`${label} (${paths.length})`}
                checked={paths.length > 0 && on === paths.length}
                indeterminate={on > 0 && on < paths.length}
                disabled={paths.length === 0}
                onChange={(v) => onToggle(paths, v)}
              />
              <span className="type-body-small skl-muted">{on} of {paths.length}</span>
            </div>
            {expanded &&
              g.rows.map((r) => {
                const pick = picks.get(r.skill.path);
                const note = r.duplicateOf ? `same name as ${r.duplicateOf}` : r.reason;
                const rename = !!pick && (r.skill.status === "taken" || r.duplicateOf !== "" || pick.rename.trim() !== "");
                return (
                  <div key={r.skill.path} className="skl-irow" data-path={r.skill.path}>
                    <div className="skl-irow__line">
                      <Checkbox label={r.skill.name} checked={!!pick} disabled={!r.selectable} onChange={(v) => onToggle([r.skill.path], v)} />
                      <span className={`skl-irow__status skl-irow__status--${r.skill.status}`}>{r.skill.status}</span>
                      {r.skill.manual_only && <span className="skl-irow__status skl-irow__status--tag">manual only</span>}
                      <Description text={r.skill.description || note} />
                      {r.skill.skill && (
                        <span className="type-body-small">
                          <Anchor to={skillHref(r.skill.skill)}>{r.skill.skill}</Anchor>
                        </span>
                      )}
                    </div>
                    {(note || rename) && (
                      <div className="skl-irow__extra">
                        {note && r.skill.description && <p className="type-body-small skl-muted">{note}</p>}
                        {rename && <TextField label="New name" value={pick.rename} onChange={(e) => onRename(r.skill.path, e.target.value)} autoComplete="off" autoCapitalize="off" spellCheck={false} />}
                      </div>
                    )}
                  </div>
                );
              })}
          </section>
        );
      })}
      </div>
    </div>
  );
}
