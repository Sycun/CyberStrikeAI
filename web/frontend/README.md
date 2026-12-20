# Frontend (React 19 + Semi Design)

CyberStrikeAI's web interface is a Vite-built React single-page application, with UI components coming from
[Semi Design](https://semi.design/zh-CN/). Pages no longer use Go templates, hand-written HTML/CSS/JS, or global `window.*` scripts.

## Layout

```
web/frontend/
├─ index.html            # Vite entry, mounts #root
├─ vite.config.mjs       # base=/static/app/, outputs to web/static/app
├─ CONTRACT.md           # Page development contract (shared modules / styles / self-check)
└─ src/
   ├─ main.jsx           # Theme, i18n, Semi ConfigProvider, HashRouter
   ├─ App.jsx            # Routes and permission guards
   ├─ lib/               # http, auth, i18n, theme, nav, format
   ├─ layout/            # Sidebar navigation, top bar, login page
   ├─ components/        # PageHeader / DataTable / StatGrid / Markdown, etc.
   ├─ pages/<page id>/   # One-to-one with routes #/<page id>
   └─ styles/app.css     # Shell and shared component styles
```

## Development

```sh
npm ci --prefix web/frontend
npm run --prefix web/frontend dev      # Local hot reload; static assets are read directly from the workspace
# Pass the backend you actually started for integration; avoid connecting to another app on the default port:
CSAI_API_ORIGIN=http://127.0.0.1:8080 npm run --prefix web/frontend dev
```

The backend is still served by Go: `go run ./cmd/server -config config.yaml`. When `CSAI_API_ORIGIN` is not set, the dev server's API returns 503 and does not connect to other services on the default port.

Browser regression: `npm run --prefix web/frontend test:ui` (requires local Chrome). Tests use an isolated browser and anonymous fixtures, intercepting all API and external network traffic and never connecting to a deployment environment; reports and screenshots are written to `playwright-report/` and `test-results/`. This test does not replace integration testing against a real backend.

## Build and Release

```sh
npm run --prefix web/frontend build
```

Output is written to `web/static/app/` (hashed filenames). The Go server serves static assets via `router.Static("/static", "./web/static")`;
`GET /` returns `web/static/app/index.html` directly, and `/api-docs` 302-redirects to `/#/api-docs`.
Build artifacts must be committed with the source; `internal/app/spa_test.go` verifies that every asset referenced by the homepage exists.

## Conventions

- Routes use hash URLs: `#/dashboard`, `#/chat?conversation=<id>`, `#/vulnerabilities?id=<id>`; deep links can be shared directly.
- Session tokens continue to use `localStorage['cyberstrike-auth']`, and requests go through `src/lib/http.js` (which attaches `Authorization` automatically).
- Theme preference continues to use `localStorage['cyberstrike-theme']` (system/light/dark), and language uses `localStorage['csai_lang']`;
  copy reuses `web/static/i18n/*.json` (default language: English, `en-US`).
- Pages may access `/api` only through `api` / `postStream`, never `fetch` directly; use `useAuth().hasPermission(...)` for permission checks.
- Adding a page: implement a default-exported component in `src/pages/<id>/index.jsx` and register it in `src/pages/registry.js` and `src/lib/nav.js`.

See [CONTRACT.md](./CONTRACT.md) for the detailed page contract.
