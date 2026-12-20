# Frontend Design System

The main application frontend has been fully migrated to [Semi Design](https://semi.design/zh-CN/) (React 19 + Vite).
The hand-written HTML/CSS/JS component system is no longer maintained.

## Structure

- Pages: `web/frontend/src/pages/<page id>/index.jsx`, routed at `#/<page id>`.
- Shared components: `web/frontend/src/components/ui.jsx` (PageHeader, SectionCard, DataTable, StatGrid, ErrorBanner, MarkdownView, JsonViewer, Drawer, etc.).
- Shell styles: `web/frontend/src/styles/app.css`, containing only layout and shared typography; always use Semi variables for colors.
- Build output: `web/static/app/`, served directly by Go.

## Colors and Theme

The brand primary color is `#3266e3` (dark mode `#81a7ff`), integrated into the Semi theme by overriding variables such as `--semi-color-primary`.
Dark mode is driven by `body[theme-mode="dark"]`, and the preference is stored in `localStorage['cyberstrike-theme']` (`system`/`light`/`dark`).

## Component Conventions

- List pages use `DataTable` + `useResource`, with consistent loading / empty / error states (`ErrorBanner`).
- Metric cards use `StatGrid`/`StatCard`; detail drawers use `Drawer` (wrapping Semi `SideSheet`).
- Dangerous actions use `confirmAction`; feedback uses `toastSuccess`/`toastError`.
- Markdown always goes through `MarkdownView` (marked + DOMPurify); do not inject HTML yourself.

## Verification

```sh
npm ci --prefix web/frontend
npm run --prefix web/frontend build
go test ./internal/app -run TestSPA -count=1
```

`internal/app/spa_test.go` verifies that the hashed assets referenced by `web/static/app/index.html` exist,
preventing missing or uncommitted build artifacts. For the page development contract, see `web/frontend/CONTRACT.md`.
