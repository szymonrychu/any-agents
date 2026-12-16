# DiffView

Reusable diff for the review screen and for Settings ("review before saving").

```tsx
import { DiffView } from "@/features/review/diff";

<DiffView
  files={[{ path: "a/b.yaml", oldPath: "a/b.yaml", status: "modified", additions: 3, deletions: 1, diff: unifiedText, rev: "v1" }]}
  mode="unified"        // or "split" (the screen picks split only from 840 px of pane)
  wrap                  // hanging indent; off scrolls each file sideways
  readOnly              // no line buttons, no comments
/>
```

- `files[].diff` is unified diff text (one file). `undefined` means not loaded: pass `loadDiff(file)` and the view fetches
  it when the file comes near the screen. `null` means nothing to show. `rev` (the head commit) is part of every cache key.
- Files start folded when `foldReason(file)` says so (generated, binary, too large, over 500 changed lines, deleted), with
  the reason in the header. Pass `folded` (a Set of paths) and `onFoldedChange` to control it, or leave both out.
- `fileActions(file)` fills the right side of the sticky file header (the review screen puts "Viewed" there).
- Comments: `comments` shows cards under their lines, `onComment(lineRef)` fires when a line number is activated (or a line
  is tapped on a touch screen), `composer` puts an editor under a line, `highlight` marks the line or range being commented.
  `onEditComment` and `onDeleteComment` add the card buttons.
- `loadSource(file)` returns the old side of the file; with it hunk headers offer "Show 20 more lines".
- `ignoreWhitespace` turns whitespace-only changes into unchanged lines.
- Plain DOM, class names only (no inline style tags), so it runs under the strict content security policy. Syntax colors
  load lazily (refractor); plain text shows first. Every color is a token, checked for 4.5 contrast by `syntax.test.ts`.
- Import `fileAnchor(path)` for the DOM id of a file section (scrolling to a file).
