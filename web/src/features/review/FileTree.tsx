import { useMemo, useState } from "react";
import { Icon } from "@/ui";
import { fileAnchor, splitPath } from "./diff";

export interface TreeFile {
  path: string;
  viewed: boolean;
  comments: number;
  /** for example the size of a file kept in LFS */
  note?: string;
}

interface Node {
  name: string;
  path: string;
  dirs: Node[];
  files: TreeFile[];
}

/** Directories with a single directory child are joined: a/b/c shows as one row. */
export function buildTree(files: readonly TreeFile[]): Node {
  const root: Node = { name: "", path: "", dirs: [], files: [] };
  for (const f of files) {
    const parts = f.path.split("/");
    let cur = root;
    parts.slice(0, -1).forEach((part, i) => {
      const path = parts.slice(0, i + 1).join("/");
      let next = cur.dirs.find((d) => d.path === path);
      if (!next) {
        next = { name: part, path, dirs: [], files: [] };
        cur.dirs.push(next);
      }
      cur = next;
    });
    cur.files.push(f);
  }
  const byName = (a: { name: string }, b: { name: string }) => a.name.localeCompare(b.name, "en", { numeric: true });
  const join = (n: Node): Node => {
    n.dirs = n.dirs.map(join).sort(byName);
    n.files.sort((a, b) => byName({ name: a.path.split("/").pop() ?? "" }, { name: b.path.split("/").pop() ?? "" }));
    while (n.name !== "" && n.files.length === 0 && n.dirs.length === 1) {
      const only = n.dirs[0]!;
      n = { name: `${n.name}/${only.name}`, path: only.path, dirs: only.dirs, files: only.files };
    }
    return n;
  };
  root.dirs = root.dirs.map(join).sort(byName);
  root.files.sort((a, b) => byName({ name: a.path }, { name: b.path }));
  return root;
}

/** The files in the order the tree shows them: folders first, then the files of each folder. */
export function orderLikeTree<T extends { path: string }>(files: readonly T[]): T[] {
  const byPath = new Map(files.map((f) => [f.path, f]));
  const out: T[] = [];
  const walk = (n: Node) => {
    n.dirs.forEach(walk);
    for (const f of n.files) out.push(byPath.get(f.path)!);
  };
  walk(buildTree(files.map((f) => ({ path: f.path, viewed: false, comments: 0 }))));
  return out;
}

export interface FileTreeProps {
  files: readonly TreeFile[];
  current: string | null;
  onSelect: (path: string) => void;
}

export function FileTree({ files, current, onSelect }: FileTreeProps) {
  const tree = useMemo(() => buildTree(files), [files]);
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const toggle = (path: string) =>
    setClosed((s) => {
      const n = new Set(s);
      if (!n.delete(path)) n.add(path);
      return n;
    });

  const renderNode = (n: Node, depth: number) => (
    <ul className="review-tree__list">
      {n.dirs.map((d) => {
        const open = !closed.has(d.path);
        return (
          <li key={d.path}>
            <button type="button" className="review-tree__dir type-label-large" aria-expanded={open} onClick={() => toggle(d.path)}>
              <Icon name={open ? "expand_more" : "chevron_right"} />
              <span className="review-tree__name">{d.name}</span>
            </button>
            {open && renderNode(d, depth + 1)}
          </li>
        );
      })}
      {n.files.map((f) => (
        <li key={f.path}>
          <button type="button" className="review-tree__file type-body-medium" aria-current={current === f.path ? "true" : undefined} data-viewed={f.viewed ? "" : undefined} onClick={() => onSelect(f.path)}>
            <span className="review-tree__spacer" aria-hidden="true" />
            <span className="review-tree__name">{splitPath(f.path).name}</span>
            {f.note && <span className="review-tree__badge type-label-small">{f.note}</span>}
            {f.comments > 0 && <span className="review-tree__badge type-label-small">{f.comments} {f.comments === 1 ? "comment" : "comments"}</span>}
            {f.viewed && (
              <span className="review-tree__viewed">
                <Icon name="check" />
                <span className="visually-hidden">Viewed</span>
              </span>
            )}
          </button>
        </li>
      ))}
    </ul>
  );

  return (
    <nav className="review-tree" aria-label="Changed files">
      {renderNode(tree, 0)}
    </nav>
  );
}

export { fileAnchor };
