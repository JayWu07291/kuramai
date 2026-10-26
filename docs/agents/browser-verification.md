# Browser verification

How to check a changed screen in the built-in browser cheaply. Measure with JavaScript; screenshot only to see the layout.

1. **Start the preview.** Once per checkout, copy `.dev.vars.example` to `.dev.vars`: it turns on the localhost bypass of the Access check, without it every `/api` call returns 500 `ACCESS_NOT_CONFIGURED`. Then `npm run dev` (API) and, after it, `npm run dev:web` (Vite, hot reload, no service worker). In the desktop app these are the `ledger-dev` and `ledger-web` entries of `.claude/launch.json`.
   - Ports are never fixed: each server takes the first free port from its fallback list in `scripts/dev-ports.ts` (API from 8787, Vite from 5174, since the entry-page prototype holds 5173), so a port held by another program is skipped. Read the real URL from the server log (`API：http://localhost:…`, Vite's `Local:`), not from the launch entry.
   - `npm run dev` writes its port to `.wrangler/dev-api-port` and Vite proxies `/api` there, so start the API first. Vite warns `port … 上沒有 API` when nothing is listening; restart `npm run dev:web` after the API is up.
   - A second API with its own data: `npm run dev -- --persist-to .wrangler/state-b` (the `ledger-dev-isolated` entry). The Vite started after it proxies to it.
   - To check only the API, start `ledger-dev` with `preview_start` and call `/api` through `javascript_tool`. Leave wrangler to the launch entries: a stray `wrangler dev` started from Bash has to be stopped by its own PID, and stopping workerd by image name also kills the user's running preview.
   - **After changing `worker/src`, restart `ledger-dev`** (`preview_stop`, then `preview_start`). A running `ledger-dev` can keep serving the old Worker, so a missing field looks like a bug in the new code (#77: `fxGainLoss` was absent until the restart). Confirm the new behaviour with one `curl http://localhost:8787/api/...` before checking the page.
2. **Finish dependent edits before reloading.** Send edits that depend on each other (a new variable and its uses) in one message, then reload. A reload between them leaves Vite serving the half-edited module, and later reloads keep the stale copy (`… is not defined`, blank page); `touch` the file to make Vite rebuild it.
3. **Reload after seeding.** Create test data through the API (`fetch('/api/...')` in `javascript_tool`), then reload the page once. Pages render the cached `bootstrap` first and the entry page takes its defaults from that first copy, so an account created after the page loaded is missing until the reload.
4. **Set the viewport first**, at the start of every batch: `resize_window` 402×874. The pane can reset it between calls, and a screenshot from a reset viewport comes back scaled and useless.
5. **Click by text with JavaScript.** `find` misses many Chinese labels on buttons. Use `javascript_tool`:
   `[...document.querySelectorAll('button')].find(b => b.textContent.trim() === '午餐').click()`
6. **Measure, don't eyeball.** One `javascript_tool` call can return everything the checklist in `ui-changes.md` asks for:
   - Entry panel height: `document.querySelector('main > section').getBoundingClientRect().height`. Compare it before and after each interaction.
   - Grid cell heights: `new Set([...document.querySelectorAll('main [role=group] > *')].map(e => e.getBoundingClientRect().height))` should hold one value.
   - Font size, weight and color of an element: `getComputedStyle(el)`.
   - Contrast: compute it from the token hex values in `web/src/styles.css`.
7. **Wait out transitions.** Drawers slide in for about 450ms, and buttons fade. After opening a Drawer, wait about 800ms in JavaScript before clicking or measuring: a click lands where the field was mid-slide, and measurements belong to the old state. To type into a field inside a Drawer, take a fresh ref with `find` after the wait, click it, then `type`. Confirm the text landed by reading the input's `value`.
8. **Screenshot last, small.** One `screenshot` with `scale: 0.5`, or a `zoom` on the region that changed, to confirm the layout. A full-size screenshot costs about four times as much and rarely shows more. Right after a Drawer opens, a screenshot can come back showing the previous frame; when it disagrees with what JavaScript measured, trust the measurement.
9. **Reset the viewport** with `preset: "desktop"` and stop the preview servers when done.

## What the local preview cannot show

The bypass means no request ever meets Cloudflare Access locally, so a change to sign-in, the service worker, or the API client can pass every local check and still break in production (#53: the cached page never reached the Access login, and every `/api` call showed `Failed to fetch`). After deploying such a change, run `curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' https://ledger.azabu-mai.workers.dev/api/bootstrap`: it must print `302` and a `cloudflareaccess.com` login URL. Then ask the user to open the app in a normal (not private) browser window that has used it before.

The iPhone home-screen app behaves differently from any desktop browser, and only the user can see it. For a bug that shows only there, ship a **diagnostic build** instead of a guessed fix: put the candidate fixes behind a temporary switch in the Settings page (stored in `localStorage`, applied before first paint, reload on change), deploy once, and let the user report which variant works. Then replace the switch with the winner. #69 took two guessed fixes that both failed, then one diagnostic build (#81) that settled it (#82).

Facts from #69, tested on iOS 27.0.1:
- `apple-mobile-web-app-status-bar-style` has no effect since iOS 26: the home-screen app always draws under the status bar.
- iOS 27 blurs a band from the top edge to well below the status bar. Only a solid header that starts at the top edge and sticks there keeps the title row sharp: the `page-header` utility in `web/src/styles.css`. A separate fixed colour bar at the top does not help.
