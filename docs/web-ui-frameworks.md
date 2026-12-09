# Web UI: should it use a frontend framework?

An evaluation written on 2026-12-09, right after the web UI was moved from plain
JavaScript to TypeScript (`server/ui/src`, bundled by esbuild).

> **Decision (2026-12-09):** adopted **Preact + `@preact/signals`**, with
> `lucide-preact` icons and a hand-written design system in the style of shadcn/ui
> (see "What about shadcn/ui?" below). The UI was rebuilt on it in one step rather
> than view by view, together with a visual redesign and a light/dark theme. The
> sections below are the evaluation as it was written. The "Where the UI stands"
> numbers describe the UI before the rewrite.

## Where the UI stands

- About 1,100 lines of TypeScript: `app.ts` (files, search, sheets and dialogs,
  share links, trash, settings, uploads), `share.ts` (public share page) and `common.ts`
  (helpers, the viewer).
- The DOM is built with a small `el(tag, attrs, ...children)` helper, which is
  hyperscript under another name. Every change re-renders a whole view by hand
  (`renderList()`, `refresh()`, `showTrash()` after each action).
- The output is about 9.7 KB of gzipped JavaScript for the app once minified (the
  committed bundle isn't minified).
- **Constraints any choice has to meet:**
  - The page CSP is `script-src 'self'`: no inline scripts and no `eval` or
    `new Function`.
  - Building the Go binary must not need Node, so the bundles stay committed.
  - The build stays a single esbuild call: no Vite, no Babel.

## What hurts today

1. **Hand-written re-rendering.** After a rename, delete or upload, the code reloads
   and rebuilds the whole list. That works, but it loses scroll position and focus,
   and every new feature has to remember to call the right `show…()`.
2. **State lives in the DOM.** Upload items keep references to their DOM nodes
   (`item.node.pct.textContent = …`). This is hard to extend with, say, a grid view
   or a "select several items" mode.
3. **Dialogs are callbacks.** `askText`, `confirmBox` and `pickFolder` are fine as they
   are, but a form with more than one field (the share dialog) gets long.

None of these is a bug today. They're the cost of the next features: multi-select,
grid view and drag to move, which the Android plan has and the web UI will want too.

## Candidates

Sizes are minified and gzipped, for a one-button counter bundled by esbuild 0.28. That
is roughly what the framework adds to the bundle.

| Option | Version | Adds (gzip) | Works with esbuild alone | Works with our CSP | Notes |
|---|---|---|---|---|---|
| **Stay vanilla** (`el()` + TS) | – | 0 | yes | yes | What we have. Fine at this size; the problems above grow with every feature. |
| **VanJS** | 1.6.2 | 1.4 KB | yes | yes | Tiny reactive states plus tag functions, very close to our `el()`. Few users, few extras (no keyed lists). |
| **Preact** (hooks, JSX) | 11.3.0 | 5.8 KB | yes (esbuild compiles JSX natively) | yes | The React model in a small package, typed well, lots of users. Components fit sheets, rows and the uploads panel. |
| **Preact + Signals** | 11.3.0 / 2.11.4 | 8.4 KB | yes | yes | Adds fine-grained state that's good for upload progress without re-rendering the list. |
| **Lit** | 3.3.3 | 6.1 KB | yes (tagged templates) | yes | Web components. Shadow DOM shuts out the global `app.css`, unless every component turns it off. Better suited to widgets than to a whole app. |
| **Mithril** | 2.3.8 | 10.1 KB | yes | yes | Has its own router and request helpers we don't need. Bigger, and fewer people use it now. |
| **Solid** | 2.0.5 | not measured | **no**: JSX needs `babel-preset-solid` (or Vite) | yes | Excellent performance, but brings a second compiler into the build. |
| **Svelte** | 5.60.2 | not measured | **no**: needs the Svelte compiler (an esbuild plugin or Vite) | yes | A different file format (`.svelte`) and the biggest change to the build. |
| **Alpine.js** (CSP build) | 3.17.6 | 24 KB | yes | only `@alpinejs/csp` | Logic lives in HTML attributes. Large for what it does, and doesn't fit a UI built in code. |
| **petite-vue** | – | – | – | **no** | Evaluates expressions with `new Function`, which the CSP blocks. Ruled out. |

## Recommendation

**Preact, with JSX compiled by esbuild, and `@preact/signals` added only if upload
progress needs it.**

- **It meets every constraint.** esbuild compiles `.tsx` with
  `jsx: automatic, jsxImportSource: preact`, with no extra tool. It never uses
  `eval`, and the bundles stay committed.
- **It costs about 6 KB gzipped**, which would take the app from about 10 KB to about
  16 KB. The bundles are served from the LAN or our own server with `no-cache` and
  ETags, so this hardly matters.
- **It solves the problems above directly.** Views become functions of state, lists
  keep their scroll position, and the uploads panel becomes a component with an
  array of items instead of DOM references.
- **It's a mainstream, typed and stable model**, which is easy for anyone (or any AI
  assistant) to pick up later.

**Runner-up:** stay vanilla. If the UI isn't going to grow much past what it is now,
the current code is small and clear enough. Moving it to TypeScript already caught
the main class of bugs (wrong field names, a missing `null` check).

**Not recommended:**
- Solid and Svelte: each adds a second compiler.
- Alpine and petite-vue: they don't fit the CSP or the code-first style.
- Lit: Shadow DOM fights the global stylesheet.

## What about shadcn/ui?

shadcn/ui is React components (Radix primitives + Tailwind) that you copy into a project.
Preact can run them through `preact/compat`, but it was measured and rejected:

- **Size:** Preact + compat + only Radix Dialog and DropdownMenu + shadcn's class helpers
  came to 52 KB gzipped, against 5.8 KB for Preact alone.
- **CSP:** Radix's scroll lock (`react-remove-scroll-bar` via `react-style-singleton`)
  injects `<style>` elements, which `style-src 'self'` blocks. Fixing that means
  weakening the CSP with `'unsafe-inline'` or nonces.
- **Build:** it needs Tailwind, a second build tool next to esbuild, and a full
  restyle that can't be done one view at a time.
- **Compatibility:** Radix is built and tested against React, not Preact.

Instead the UI copies shadcn's *look* (zinc colour tokens in oklch, 10px radius, 1px
borders, soft shadows, the 3px focus ring) into plain CSS custom properties and
implements the few components it needs (button, input, select, switch, segmented
control, card, badge, dialog/sheet, dropdown/action-sheet menu, toast, skeleton) as
small Preact components.

## Result

| | Before (vanilla TS) | After (Preact) |
|---|---|---|
| `app.js` (minified, gzipped) | ≈ 9.7 KB | ≈ 32 KB (Preact 5.8, signals 3, icons 5, the rest is the larger UI) |
| `app.css` | 146 lines | design system, light and dark |
| CSP | strict | unchanged, strict |
| Build | esbuild | esbuild (still one call, no other tools) |

## How a migration would go (as planned before the decision)

The migration can be done one piece at a time, because Preact can render into a single
element while the rest of the page stays as it is:

1. Add `preact`, switch the build to `.tsx`, and leave `index.html` and `app.css`
   unchanged.
2. Move the uploads panel to a component first, since that's where DOM-held state
   hurts most.
3. Then the sheet dialogs, then the file list and search, then the trash, share links
   and settings views.
4. Move the share page last; it's small and self-contained.
5. Keep `el()` until nothing uses it, then delete it.

Each step can be tested in the browser and merged by itself.
