import { Scalar, isMap, isScalar, isSeq, parseDocument, stringify } from "yaml";
import type { Document, Node as YNode, Pair, YAMLMap, YAMLSeq } from "yaml";
import type { Path } from "./path";

/**
 * The YAML text is the only source of truth. Every edit here takes text and returns text.
 * An edit of an existing scalar replaces only that node's text range. Adding or removing a key or a
 * list item inserts or cuts whole lines where the layout allows it, and otherwise goes through
 * setIn / deleteIn and prints with lineWidth 0. Comments, order, anchors and unknown fields stay.
 */

export type ScalarValue = string | number | boolean;
const isScalarValue = (v: unknown): v is ScalarValue => typeof v === "string" || typeof v === "number" || typeof v === "boolean";

export function parseText(text: string): Document.Parsed {
  return parseDocument(text, { keepSourceTokens: false });
}

export interface ParseProblem {
  message: string;
  line: number;
  col: number;
  from: number;
  to: number;
}

/** Where and why the text does not parse. Empty when it does. */
export function parseProblems(text: string): ParseProblem[] {
  const doc = parseText(text);
  return doc.errors.map((e) => ({
    message: cleanYamlMessage(e.message),
    line: e.linePos?.[0]?.line ?? 1,
    col: e.linePos?.[0]?.col ?? 1,
    from: e.pos[0],
    to: Math.max(e.pos[1], e.pos[0] + 1),
  }));
}

function cleanYamlMessage(message: string): string {
  return message.split("\n")[0]?.replace(/ at line \d+, column \d+:?$/, "").trim() ?? message;
}

export function valueAt(text: string, path: Path): unknown {
  const doc = parseText(text);
  if (path.length === 0) return doc.toJS();
  return (doc.getIn(path) as { toJSON?: () => unknown } | undefined)?.toJSON?.() ?? doc.getIn(path);
}

export function toJS(text: string): unknown {
  return parseText(text).toJS();
}

const lineStart = (text: string, pos: number): number => text.lastIndexOf("\n", pos - 1) + 1;
function lineEnd(text: string, pos: number): number {
  const i = text.indexOf("\n", pos);
  return i === -1 ? text.length : i;
}
const column = (text: string, pos: number): number => pos - lineStart(text, pos);

export function detectIndent(text: string): number {
  let step = 0;
  let prev = 0;
  for (const line of text.split("\n")) {
    if (!line.trim() || line.trimStart().startsWith("#")) continue;
    const n = line.length - line.trimStart().length;
    if (n > prev && (step === 0 || n - prev < step)) step = n - prev;
    prev = n;
  }
  return step >= 2 && step <= 8 ? step : 2;
}

/** True when sequences sit under their key without extra indentation ("key:\n- a"). */
function detectIndentSeq(text: string): boolean {
  const lines = text.split("\n");
  for (let i = 0; i + 1 < lines.length; i++) {
    const a = lines[i] ?? "";
    const b = lines[i + 1] ?? "";
    if (/^\s*[^\s#-][^:]*:\s*$/.test(a) && /^\s*- /.test(b)) {
      const ia = a.length - a.trimStart().length;
      const ib = b.length - b.trimStart().length;
      return ib > ia;
    }
  }
  return true;
}

function print(doc: Document, original: string): string {
  const out = doc.toString({ lineWidth: 0, indent: detectIndent(original), indentSeq: detectIndentSeq(original) });
  return original.endsWith("\n") || out.endsWith("\n") ? out : out + "\n";
}

interface Located {
  node: YNode | null;
  parent: YAMLMap | YAMLSeq | null;
  pair: Pair | null;
  index: number;
}

function locate(doc: Document.Parsed, path: Path): Located {
  const node = (doc.getIn(path, true) as YNode | undefined) ?? null;
  if (path.length === 0) return { node: doc.contents as YNode | null, parent: null, pair: null, index: -1 };
  const parent = doc.getIn(path.slice(0, -1), true) as YNode | undefined;
  const last = path[path.length - 1] as string | number;
  if (isMap(parent)) {
    const index = parent.items.findIndex((p) => (isScalar(p.key) ? p.key.value : p.key) === last);
    return { node, parent, pair: parent.items[index] ?? null, index };
  }
  if (isSeq(parent)) return { node, parent, pair: null, index: typeof last === "number" ? last : -1 };
  return { node, parent: null, pair: null, index: -1 };
}

function isBlock(node: unknown): node is YAMLMap | YAMLSeq {
  return (isMap(node) || isSeq(node)) && !node.flow && node.items.length > 0;
}

/** Offset just after the content of a node, moved to its line end (or kept when it is already after a newline). */
function afterNode(text: string, node: YNode | null, fallbackPos: number): number {
  const pos = node?.range?.[1] ?? fallbackPos;
  if (pos > 0 && text[pos - 1] === "\n") return pos;
  return lineEnd(text, pos);
}

/** Splice whole lines in after `pos` (an end of line, or a line start after a newline). */
function insertLines(text: string, pos: number, lines: string[]): string {
  if (pos > 0 && text[pos - 1] === "\n") return text.slice(0, pos) + lines.join("\n") + "\n" + text.slice(pos);
  return text.slice(0, pos) + "\n" + lines.join("\n") + text.slice(pos);
}

function indentLines(block: string, col: number): string[] {
  return block
    .replace(/\n$/, "")
    .split("\n")
    .map((l) => (l ? " ".repeat(col) + l : l));
}

function renderScalar(value: ScalarValue, prevType: string | undefined, blockIndent: number): string {
  if (typeof value !== "string") return stringify(value, { lineWidth: 0 }).replace(/\n$/, "");
  const s = new Scalar(value);
  if (value.includes("\n")) s.type = prevType === "BLOCK_FOLDED" ? "BLOCK_FOLDED" : "BLOCK_LITERAL";
  else if (prevType === "QUOTE_DOUBLE" || prevType === "QUOTE_SINGLE") s.type = prevType;
  const raw = stringify(s, { lineWidth: 0 }).replace(/\n$/, "");
  if (!s.type?.startsWith("BLOCK")) return raw;
  const [head, ...rest] = raw.split("\n");
  return [head, ...rest.map((l) => (l ? " ".repeat(blockIndent) + l : l))].join("\n");
}

function replaceScalar(text: string, doc: Document.Parsed, path: Path, loc: Located, value: ScalarValue): string | null {
  const node = loc.node;
  if (!isScalar(node) || !node.range) return null;
  const [start, valueEnd] = node.range;
  if (start === valueEnd) return null;
  const prevType = node.type ?? undefined;
  const prevBlock = prevType === "BLOCK_LITERAL" || prevType === "BLOCK_FOLDED";
  let end = valueEnd;
  if (prevBlock && text[end - 1] === "\n") end -= 1;
  let blockIndent: number;
  if (prevBlock) {
    const body = text.slice(start, end).split("\n").slice(1).find((l) => l.trim());
    blockIndent = body ? body.length - body.trimStart().length : 0;
  } else blockIndent = 0;
  if (!blockIndent) {
    const step = detectIndent(text);
    const keyNode = loc.pair?.key as YNode | undefined;
    if (keyNode?.range) blockIndent = column(text, keyNode.range[0]) + step;
    else {
      const ls = lineStart(text, start);
      const dash = text.lastIndexOf("-", start);
      blockIndent = (dash >= ls ? dash - ls : column(text, start)) + step;
    }
  }
  void doc;
  void path;
  return text.slice(0, start) + renderScalar(value, prevType, blockIndent) + text.slice(end);
}

function insertPair(text: string, parent: YAMLMap, key: string, value: unknown): string | null {
  if (!isBlock(parent) || !isMap(parent)) return null;
  const last = parent.items[parent.items.length - 1];
  const first = parent.items[0];
  const firstKey = first?.key as YNode | undefined;
  if (!last || !firstKey?.range) return null;
  const col = column(text, firstKey.range[0]);
  const lastKey = last.key as YNode;
  const pos = afterNode(text, (last.value as YNode | null) ?? null, lastKey.range?.[1] ?? 0);
  const block = stringify({ [key]: value }, { lineWidth: 0, indent: detectIndent(text) });
  return insertLines(text, pos, indentLines(block, col));
}

function insertItem(text: string, parent: YAMLSeq, value: unknown): string | null {
  if (!isBlock(parent) || !isSeq(parent)) return null;
  const last = parent.items[parent.items.length - 1] as YNode | undefined;
  if (!last?.range) return null;
  const ls = lineStart(text, last.range[0]);
  const dash = text.lastIndexOf("-", last.range[0]);
  if (dash < ls) return null;
  const pos = afterNode(text, last, last.range[1]);
  const block = stringify([value], { lineWidth: 0, indent: detectIndent(text), indentSeq: false });
  return insertLines(text, pos, indentLines(block, dash - ls));
}

/** Sets the value at a path. Existing scalars change in place; new keys and items are inserted as lines. */
export function setAt(text: string, path: Path, value: unknown): string {
  const doc = parseText(text);
  if (doc.errors.length) return text;
  const loc = locate(doc, path);
  if (loc.node && isScalarValue(value)) {
    const done = replaceScalar(text, doc, path, loc, value);
    if (done !== null) return done;
  }
  if (!loc.node && !loc.pair && isMap(loc.parent) && typeof path[path.length - 1] === "string") {
    const done = insertPair(text, loc.parent, path[path.length - 1] as string, value);
    if (done !== null) return done;
  }
  if (path.length === 0) return text;
  doc.setIn(path, value);
  return print(doc, text);
}

/** Cuts the line(s) of one key or list item. */
function cutNode(text: string, startNode: YNode | undefined, endNode: YNode | null, startPos: number): string | null {
  const ls = lineStart(text, startPos);
  if (text.slice(ls, startPos).trim() !== "") return null; // first key of a list item shares its line with the dash
  const end = afterNode(text, endNode, startNode?.range?.[1] ?? startPos);
  const cutTo = end > 0 && text[end - 1] === "\n" ? end : end + 1;
  if (cutTo > text.length) return null;
  return text.slice(0, ls) + text.slice(cutTo);
}

export function removeAt(text: string, path: Path): string {
  const doc = parseText(text);
  if (doc.errors.length) return text;
  const loc = locate(doc, path);
  if (!loc.parent) return text;
  if (loc.parent.items.length > 1) {
    if (isMap(loc.parent) && loc.pair) {
      const key = loc.pair.key as YNode;
      if (key.range) {
        const done = cutNode(text, key, (loc.pair.value as YNode | null) ?? null, key.range[0]);
        if (done !== null) return done;
      }
    } else if (isSeq(loc.parent) && loc.node?.range && !loc.parent.flow) {
      const dash = text.lastIndexOf("-", loc.node.range[0]);
      if (dash >= lineStart(text, loc.node.range[0])) {
        const done = cutNode(text, loc.node, loc.node, dash);
        if (done !== null) return done;
      }
    }
  }
  doc.deleteIn(path);
  return print(doc, text);
}

/** Moves a list item one place up (-1) or down (1), swapping the lines of the two items. */
export function moveAt(text: string, path: Path, delta: -1 | 1): string {
  const doc = parseText(text);
  if (doc.errors.length) return text;
  const loc = locate(doc, path);
  if (!isSeq(loc.parent)) return text;
  const a = loc.index;
  const b = a + delta;
  const items = loc.parent.items as YNode[];
  if (b < 0 || b >= items.length) return text;
  const lo = Math.min(a, b);
  const hi = Math.max(a, b);
  const block = (i: number): [number, number] | null => {
    const n = items[i];
    if (!n?.range) return null;
    const dash = text.lastIndexOf("-", n.range[0]);
    const ls = lineStart(text, n.range[0]);
    if (dash < ls || text.slice(ls, dash).trim() !== "") return null;
    const end = afterNode(text, n, n.range[1]);
    return [ls, end > 0 && text[end - 1] === "\n" ? end : end + 1];
  };
  const x = block(lo);
  const y = block(hi);
  if (x && y && !loc.parent.flow && y[1] <= text.length && text[y[1] - 1] === "\n" && text[x[1] - 1] === "\n") {
    return text.slice(0, x[0]) + text.slice(y[0], y[1]) + text.slice(x[1], y[0]) + text.slice(x[0], x[1]) + text.slice(y[1]);
  }
  const seq = doc.getIn(path.slice(0, -1), true) as YAMLSeq;
  const [item] = seq.items.splice(a, 1);
  seq.items.splice(b, 0, item as YNode);
  return print(doc, text);
}

/** Adds an item at the end of the list at `path`, creating the list when it is missing. */
export function appendAt(text: string, path: Path, value: unknown): string {
  const doc = parseText(text);
  if (doc.errors.length) return text;
  const seq = doc.getIn(path, true) as YNode | undefined;
  if (isSeq(seq)) {
    const done = insertItem(text, seq, value);
    if (done !== null) return done;
    seq.add(doc.createNode(value));
    return print(doc, text);
  }
  return setAt(text, path, [value]);
}

/** Renames a key of a map by replacing the key's text only. */
export function renameKeyAt(text: string, path: Path, newKey: string): string {
  const doc = parseText(text);
  if (doc.errors.length) return text;
  const loc = locate(doc, path);
  const key = loc.pair?.key as YNode | undefined;
  if (!key?.range || !loc.parent || isSeq(loc.parent)) return text;
  const [from, to] = key.range;
  return text.slice(0, from) + stringify(newKey, { lineWidth: 0 }).replace(/\n$/, "") + text.slice(to);
}

/** Replaces a whole value (a map, a list) from a small YAML snippet written by the person. */
export function setFromYaml(text: string, path: Path, snippet: string): { text: string; error?: string } {
  const sub = parseDocument(snippet);
  if (sub.errors.length) return { text, error: cleanYamlMessage(sub.errors[0]?.message ?? "Cannot read this YAML") };
  return { text: setAt(removeIfNeeded(text, path), path, sub.toJS()) };
}

function removeIfNeeded(text: string, path: Path): string {
  const doc = parseText(text);
  const loc = locate(doc, path);
  if (loc.node && !isScalar(loc.node)) {
    doc.setIn(path, null);
    doc.deleteIn(path);
    return print(doc, text);
  }
  return text;
}

export interface NodeSpan {
  /** offset of the first character of the key (or the value when there is no key) */
  from: number;
  to: number;
  startLine: number;
  endLine: number;
}

/** Text span of the field at a path, for "Show in YAML", problem ranges and tests. Falls back to the closest parent. */
export function spanAt(text: string, path: Path, doc: Document.Parsed = parseText(text), valueOnly = false): NodeSpan | null {
  for (let n = path.length; n >= 0; n--) {
    const p = path.slice(0, n);
    const loc = locate(doc, p);
    const key = loc.pair?.key as YNode | undefined;
    const node = loc.node;
    const from = (valueOnly && n === path.length ? node?.range?.[0] : undefined) ?? key?.range?.[0] ?? node?.range?.[0];
    let to = node?.range?.[1] ?? key?.range?.[1];
    if (from === undefined || to === undefined) continue;
    if (to > from && text[to - 1] === "\n") to -= 1;
    return { from, to, startLine: text.slice(0, from).split("\n").length, endLine: text.slice(0, to).split("\n").length };
  }
  return null;
}

/** Offset of the key at a path, or of the closest parent. */
export function offsetAt(text: string, path: Path): number {
  return spanAt(text, path)?.from ?? 0;
}
