# Browser verification

How to check a changed screen in the built-in browser cheaply: measure with `window.__ledgerCheck()`, screenshot only to see the layout.

1. **Start the preview.** Once per checkout, copy `.dev.vars.example` to `.dev.vars`: it turns on the localhost bypass of the Access check, without it every `/api` call returns 500 `ACCESS_NOT_CONFIGURED`. Then start `ledger-dev` (API) and, after it, `ledger-web` (Vite, hot reload, no service worker) from `.claude/launch.json`, and open the Vite URL: the API's own URL serves a built copy whose service worker keeps the old build.
   - Ports are never fixed: each server takes the first free port from its fallback list in `scripts/dev-ports.ts` (API from 8787, Vite from 5174). Read the real URL from the server log (`API：http://localhost:…`, Vite's `Local:`).
   - `npm run dev` writes its port to `.wrangler/dev-api-port` and Vite proxies `/api` there, so start the API first; restart `ledger-web` if Vite warns `port … 上沒有 API`.
   - A second API with its own data: the `ledger-dev-isolated` entry.
   - Leave wrangler to the launch entries: a stray `wrangler dev` started from Bash has to be stopped by its own PID, and stopping workerd by image name also kills the user's running preview.
   - **After changing `worker/src`, restart `ledger-dev`**: a running one can keep serving the old Worker (#77). Confirm with one `curl http://localhost:<port>/api/...` before checking the page.
2. **Finish dependent edits before reloading.** A reload between two dependent edits leaves Vite serving the half-edited module (`… is not defined`, blank page); `touch` the file to make it rebuild.
3. **Seed, then reload.** Create test data with `fetch('/api/...')` in `javascript_tool`, then reload once: pages render the cached `bootstrap` first.
4. **Set the viewport first** in every batch: `resize_window` 402×874, `colorScheme` light, then again with dark. The pane can reset it between calls.
5. **Measure in one call.** `window.__ledgerCheck()` (from `web/src/dev-check.ts`, dev mode only) returns the viewport, the entry panel height, the grid cell heights, and every element that breaks a rule: `fontSizes`, `fontWeights`, `contrast`, `tapTargets` (32px chips and 40px first-row controls are allowed). Empty lists pass.
   - `await __ledgerCheck.steps(['收入', '轉帳', '支出'])` clicks each button by its text, waits out the Drawer transition, and returns `heights`: one value means the panel kept its height.
   - `__ledgerCheck.click('午餐')` clicks by text; `find` misses many Chinese labels.
   - To type into a field inside a Drawer, wait about 800ms after it opens, take a fresh ref with `find`, click it, `type`, and read the input's `value`.
6. **Screenshot last, small.** One `screenshot` with `scale: 0.5`, or a `zoom` on the changed region. Right after a Drawer opens a screenshot can show the previous frame; trust the measurement.
7. **Reset the viewport** with `preset: "desktop"` and stop the preview servers.

## What the local preview cannot show

The bypass means no request ever meets Cloudflare Access locally, so a change to sign-in, the service worker, or the API client can pass every local check and still break in production (#53). After deploying such a change, run `curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' https://ledger.azabu-mai.workers.dev/api/bootstrap`: it must print `302` and a `cloudflareaccess.com` login URL. Then ask the user to open the app in a normal (not private) window that has used it before.

The iPhone home-screen app behaves differently from any desktop browser, and only the user can see it. For a bug that shows only there, ship a **diagnostic build** instead of a guessed fix: put the candidate fixes behind a temporary switch in the Settings page (stored in `localStorage`, applied before first paint, reload on change), deploy once, and let the user report which variant works (#69, #81, #82).

Facts from #69, tested on iOS 27.0.1:
- `apple-mobile-web-app-status-bar-style` has no effect since iOS 26: the home-screen app always draws under the status bar.
- iOS 27 blurs a band from the top edge to well below the status bar. Only a solid header that starts at the top edge and sticks there keeps the title row sharp: the `page-header` utility in `web/src/styles.css`.
