# any-agents web

React 19, Vite 8, TypeScript 6 (strict). Exact versions are pinned. TypeScript 7 is not used: typescript-eslint and the
OpenAPI generators need the JS API that 7 does not ship.

Scripts: `dev`, `build`, `test`, `check` (types, lint, design rules, unit, build), `e2e` (Playwright: Chromium 1440x900, 820x1180,
390x844, 360x800 and WebKit 390x844, axe in both themes), `icons`.

## Rules

- Only `src/ui` imports `@m3e/*` (ESLint). Screens use `@/ui` and tokens.
- `src/features` and `src/app` have no hex colors, color functions or px font sizes (`scripts/design-rules.mjs`). Type is `.type-*` classes.
- Nothing loads from another host. Preview sends `style-src 'self' 'nonce-...'`; every e2e test fails on a CSP violation or console error.
  Dev is looser (HMR needs inline styles).
- Theme: `src/theme`. Seed to `--md-sys-color-*` and `--app-color-*` (needs-you, added, removed), written to `:root` through the CSSOM;
  `public/boot.js` applies the cached tokens before first paint. Per device in localStorage.
- One stylesheet for the whole app (`cssCodeSplit: false`), linked in `index.html`. With a stylesheet per route, WebKit gives elements that
  are inserted while the next route's stylesheet loads no box (a snackbar, buttons), and the first layout read in any ResizeObserver
  callback raises "ResizeObserver loop completed with undelivered notifications". Every class is therefore global: prefix it with its feature.
- Icons: add a name to `src/ui/icon-names.txt`, run `npm run icons` (builds the subset font and `icon-names.ts`).

## Hand-written components in `src/ui` (and why)

- Snackbar: m3e has no React wrapper, 3 s default and no queue. Ours: queue, 6 s, optional action, message repeated in a live region.
- Banner: m3e has none.
- StateShape: own SVG, one shape per agent state; the working shape morphs by rAF and keeps moving under reduced motion.
- Link handling: m3e link elements navigate in an async click handler that runs before any bubbling listener, so `NavigationBar`,
  `NavigationRail`, `Button href` and `ListItem href` cancel the click in the capture phase (`useCaptureClick`).
- Not used on purpose: m3e `auto` breakpoints (not Material's), `m3e-segmented-button` and navigation drawer (replaced by the connected
  button group and the expanded rail). The modal rail is a native `<dialog>` around `NavigationRail`.

## `src/ui` API

`import { ... } from "@/ui"` (`src/ui/index.ts`): Icon, Button, IconButton, Fab, ButtonGroup, FilterChip, AssistChip, ChipSet, Card, List,
ListItem, Tabs, TextField, TextArea, Select, Switch, Checkbox, RadioGroup, SearchField, Dialog, BottomSheet, Menu, MenuItem, Tooltip,
SnackbarProvider and useSnackbar, Skeleton, Progress, Divider, Badge, Banner, TopAppBar, NavigationBar, NavigationRail, Toolbar, StateShape.
All are controlled from React and take `ref` (focus()). Icon-only controls require `label`.

## App

- `useBreakpoint()`: compact under 600, medium 600, expanded 840, large 1200, extra large 1600.
- Compact: bar of four plus a menu button that opens the modal rail with all ten. Medium and wide: the main rail is thin (96 px) by
  on load, and its "Navigation" toggle expands it to 220 px until the next navigation.
- Shortcut `[` toggles the main rail (opens the menu on a phone). Not active in text fields. Listed in Settings, Appearance.
- `RailStack` renders nested rails: levels are lists, outermost first, the last is the detail. From 840 px the outer levels fold into
  thin rails with their own hamburger once a deeper level opens (with 3 or more levels every level but the last is thin; only
  the 2-level case keeps the first level full); below 840 px one level shows at a time and the back arrow goes up one level. `]` folds or expands the innermost thin
  rail. `ListDetail` is its two-level form.
- `PaneHeader` (title, subtitle, leading, actions, scrolled): compact and medium render it into the top app bar as the h1 (with a back
  arrow for details); wider windows render a header row in the pane. `ListDetail` provides the pane context. `Page` is a single pane.
  `useHideNavBar()` lets a detail replace the bar; `usePageTitle()` sets the tab title.
- The RAG, Skills and Specifications screens read where each lives from the system description (`getSystem()`); a module without a url shows no link.

## Data layer

- The server API types and fetch SDK in `src/api/generated` come from `../api/openapi.json`: `npm run generate:api`, commit the result (`npm run check` fails when it is stale). Screens never import them; each area maps the contract to the UI types in `src/api/http/<area>.ts` (its methods and its event mappers).
- A production build talks to the server on the same origin and contains no mock (`npm run check:dist` fails if it does). `npm run dev` and the e2e build (`npm run build:mock`) run the in-memory mock, `?scenario=` and `?clock=frozen` in the URL.
