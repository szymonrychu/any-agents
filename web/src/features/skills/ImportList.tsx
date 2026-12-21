import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { RepoScan } from "@/api";
import { Anchor } from "@/features/rag/Related";
import { Button, Checkbox, FilterChip, FilterChipSet, IconButton, Isolate, SearchField, TextField } from "@/ui";
import { filterOf, importGroups, STATUS_FILTERS } from "./model";
import type { ImportRow, Pick, StatusFilter } from "./model";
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
  const [kinds, setKinds] = useState<ReadonlySet<StatusFilter>>(new Set());
  const anchor = useRef<string | null>(null);
  const term = q.trim().toLowerCase();
  const narrowed = term !== "" || kinds.size > 0;
  const shown = rows.filter((r) => (kinds.size === 0 || kinds.has(filterOf(r))) && (!term || `${r.label} ${r.skill.description} ${r.skill.path}`.toLowerCase().includes(term)));
  const groups = importGroups(shown);
  const [folded, setFolded] = useState<ReadonlySet<string>>(new Set());
  const flip = (folder: string) => setFolded((o) => new Set(o.has(folder) ? [...o].filter((f) => f !== folder) : [...o, folder]));
  const count = (k: StatusFilter) => rows.filter((r) => filterOf(r) === k).length;
  const flipKind = (k: StatusFilter) => setKinds((o) => new Set(o.has(k) ? [...o].filter((x) => x !== k) : [...o, k]));
  const visible = groups.filter((g) => narrowed || !folded.has(g.folder)).flatMap((g) => g.rows);
  const pick = (path: string, on: boolean, shift: boolean) => {
    const from = visible.findIndex((r) => r.skill.path === anchor.current);
    const to = visible.findIndex((r) => r.skill.path === path);
    const span = shift && from >= 0 && to >= 0 ? visible.slice(Math.min(from, to), Math.max(from, to) + 1).filter((r) => r.selectable) : [];
    onToggle(span.length > 0 ? span.map((r) => r.skill.path) : [path], on);
    anchor.current = path;
  };
  useEffect(() => {
    if (!reveal) return;
    const frame = requestAnimationFrame(() => {
      const node = document.querySelector(`.skl-irow[data-path="${CSS.escape(reveal.path)}"]`);
      node?.scrollIntoView({ block: "center" });
      const group = rows.find((r) => r.skill.path === reveal.path)?.group;
      if (group !== undefined) setFolded((o) => new Set([...o].filter((f) => f !== group)));
      onRevealed();
    });
    return () => cancelAnimationFrame(frame);
  }, [reveal, rows, onRevealed]);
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
        <Button variant="text" onClick={() => setFolded(new Set())}>
          Expand all
        </Button>
        <Button variant="text" onClick={() => setFolded(new Set(rows.map((r) => r.group)))}>
          Collapse all
        </Button>
        <FilterChipSet label="Status">
          {STATUS_FILTERS.filter((f) => count(f.key) > 0).map((f) => (
            <FilterChip key={f.key} selected={kinds.has(f.key)} onSelectedChange={() => flipKind(f.key)}>
              {`${f.label} (${count(f.key)})`}
            </FilterChip>
          ))}
        </FilterChipSet>
      </div>
      <div className="skl-list__rows">
      {groups.map((g) => {
        const label = g.folder === "" ? scan.repo : g.folder;
        const paths = g.rows.filter((r) => r.selectable).map((r) => r.skill.path);
        const on = paths.filter((p) => picks.has(p)).length;
        const expanded = narrowed || !folded.has(g.folder);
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
                const chosen = picks.get(r.skill.path);
                const note = r.duplicateOf ? `same name as ${r.duplicateOf}` : r.reason;
                const rename = !!chosen && (r.skill.status === "taken" || r.duplicateOf !== "" || chosen.rename.trim() !== "");
                return (
                  <div key={r.skill.path} className={`skl-irow${r.nameless ? " skl-irow--nameless" : ""}`} data-path={r.skill.path}>
                    <div
                      className="skl-irow__line"
                      onClickCapture={(e) => {
                        if (!r.selectable || !e.shiftKey || (e.target as HTMLElement).closest("button, a")) return;
                        e.preventDefault();
                        e.stopPropagation();
                        pick(r.skill.path, !chosen, true);
                      }}
                      onClick={(e) => {
                        if (r.selectable && !(e.target as HTMLElement).closest("button, a, label, m3e-checkbox, input")) pick(r.skill.path, !chosen, false);
                      }}
                    >
                      <Checkbox label={r.label} checked={!!chosen} disabled={!r.selectable} onChange={(v) => pick(r.skill.path, v, false)} />
                      <span className={`skl-irow__status skl-irow__status--${r.skill.status}`} title={note || undefined}>{r.skill.status}</span>
                      {r.skill.manual_only && <span className="skl-irow__status skl-irow__status--tag">manual only</span>}
                      <Description text={r.skill.description || note} />
                      {r.skill.skill && (
                        <span className="type-body-small">
                          <Anchor to={skillHref(r.skill.skill)}>{r.skill.skill}</Anchor>
                        </span>
                      )}
                    </div>
                    {(rename || r.skill.status === "edited") && (
                      <div className="skl-irow__extra">
                        {note && <p className="type-body-small skl-muted">{note}</p>}
                        {rename && <TextField label="New name" value={chosen.rename} onChange={(e) => onRename(r.skill.path, e.target.value)} autoComplete="off" autoCapitalize="off" spellCheck={false} />}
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
