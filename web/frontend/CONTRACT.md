# Frontend Contract (React 19 + Semi Design)

All pages are implemented under `web/frontend/src/pages/<page id>/`, with a fixed entry point `index.jsx` that default-exports the page component.
Page IDs map one-to-one to routes `#/<page id>`; see `src/pages/registry.js` and `src/lib/nav.js` for the list.

## Only Allowed Shared Dependencies

```js
import { Button, Card, Table, Form, Modal, Select, Input, Tabs, Tag, Space, Typography,
         Banner, Descriptions, Popconfirm, Toast, Tooltip, Switch, Checkbox, Radio, RadioGroup,
         DatePicker, Progress, Spin, Empty, List, Timeline, Collapse, Pagination, TextArea,
         Avatar, Badge, Divider, SideSheet, Tree, TreeSelect, Upload, Slider, Steps, SplitButton,
         ButtonGroup, Skeleton, Notification } from '@douyinfe/semi-ui';
import { IconPlus, IconRefresh, IconSearch, IconDelete, IconEdit } from '@douyinfe/semi-icons';
```

Routing: `react-router-dom` v7 (`useNavigate`, `useSearchParams`, `useParams`, `Link`).
Graphics: `cytoscape` (only needed by deep-assessments / projects). Terminal: `@xterm/xterm` + `@xterm/addon-fit`.
Markdown: always use `MarkdownView`; do not import marked/dompurify yourself.

Do not add npm dependencies, do not call `fetch` directly, do not write `window.xxx` globals, and do not perform DOM queries (`document.getElementById`).

## Shared Modules

```js
import { api, downloadFile, postStream, errorMessage } from '../../lib/http';
import { useAuth } from '../../lib/auth';          // { user, roles, hasPermission('x:read'), hasAnyPermission([...]), refresh }
import { useT } from '../../lib/i18n';             // t('key', { n: 1 }, 'English default')
import { useResource, useInterval, useDebounced, useLocalStorage } from '../../components/hooks';
import {
  PageHeader, SectionCard, StatGrid, StatCard, DataTable, ErrorBanner, SeverityTag, StatusTag,
  CopyButton, MarkdownView, JsonViewer, KeyValueList, toastSuccess, toastWarning, toastError,
  Drawer, confirmAction
} from '../../components/ui';
```

`api` usage: `api.get('/vulnerabilities', { page: 1, page_size: 20 })`, `api.post('/x', body)`,
`api.put`, `api.del`. Paths omit the `/api` prefix (added automatically). Return values are parsed JSON; non-2xx responses throw `ApiError`.

`useResource(loader, deps)` returns `{ data, loading, error, reload, setData }`; use it for all list pages.

The key passed to `t(key, vars, fallback)` comes from the catalog files in `web/static/i18n/` (for example `en-US.json` and `zh-CN.json`). Missing keys fall back through the active language, English, and Chinese; the third argument is the final fallback and should be English.
All UI copy must go through `t(...)` using keys from the catalogs. English is the default and fallback UI copy; do not hardcode Chinese text.

## Styles

Page-specific styles go in a sibling `page.css` file and are imported in `index.jsx` with `import './page.css';`.
Create, edit, import, and detail views all use the shared `Drawer`; long content scrolls inside the drawer body, and action buttons sit at the bottom of the drawer. Use `confirmAction` or a confirmation dialog for short confirmations such as delete or terminate.
Only a small amount of layout CSS (flex/grid/spacing) is allowed; always use Semi variables for colors:
`var(--semi-color-bg-1)`, `var(--semi-color-border)`, `var(--semi-color-text-2)`, `var(--semi-color-primary)`, etc.
Do not copy legacy CSS files or define a separate custom color palette.

## Data Contract Sources

Backend endpoints are registered in `internal/app/app.go` (`setupRoutes`); see `internal/handler/*.go` for response shapes.
Legacy frontend calls live in `web/static/js/<module>.js`; use the legacy code plus handlers as the source of truth for field names and request bodies—do not invent fields.
Page containers in `web/templates/index.html` (`id="page-<id>"`) can be checked for existing interactions and field hints.

## Page Completion Criteria

1. First load displays real data (GET) with loading / empty / error states (`ErrorBanner` + `onRetry`).
2. Primary actions work: list + detail drawer + create/edit form + delete confirmation + refresh; write-action buttons use `hasPermission('x:write')` to disable or hide.
3. Deep links: pages identified by id read from `useSearchParams()` (e.g. `#/vulnerabilities?id=xxx`) and write back to the URL after actions.
4. Do not modify `src/pages/registry.js`, `src/lib/*`, `src/components/*`, `src/layout/*`, or `src/styles/app.css`.
5. Files may be split freely within the page directory; keep individual files under 500 lines when possible.

## Self-Check (do not run a full-site build, to avoid interfering with other pages)

```sh
cd web/frontend
npx esbuild src/pages/<page>/index.jsx --bundle --jsx=automatic --format=esm \
  --external:react --external:react-dom --external:react-router-dom \
  --external:@douyinfe/* --external:cytoscape --external:marked --external:dompurify \
  --outdir=/tmp/csai-check-<page>
```

When a page imports `page.css`, you must use `--outdir` (`--outfile=/dev/null` also writes `/dev/null.css` and fails).
This command only validates syntax and local relative imports; `--external:@douyinfe/*` skips resolving Semi export names—
the final check is `npm run build`. Named imports must be real Semi exports (import `Drawer` from `components/ui`; Semi v2 uses `SideSheet`).

After completion, list in your final reply: page id, endpoints used, interactions verified, and known issues.
