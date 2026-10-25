# Browser verification

How to check a changed screen in the built-in browser cheaply. Measure with JavaScript; screenshot only to see the layout.

1. **Start the preview.** Once per checkout, copy `.dev.vars.example` to `.dev.vars`: it turns on the localhost bypass of the Access check, without it every `/api` call returns 500 `ACCESS_NOT_CONFIGURED`. Then `npm run dev` (API on 8787) and `npm run dev:web` (Vite, hot reload, no service worker). In the desktop app these are the `ledger-dev` and `ledger-web` entries of `.claude/launch.json`; `ledger-web` serves on 5174 because the entry-page prototype holds 5173.
   - To check only the API, start `ledger-dev` with `preview_start` and call `/api` through `javascript_tool`. Leave wrangler to the launch entries: a stray `wrangler dev` started from Bash has to be stopped by its own PID, and stopping workerd by image name also kills the user's running preview.
2. **Reload after seeding.** Create test data through the API (`fetch('/api/...')` in `javascript_tool`), then reload the page once. Pages render the cached `bootstrap` first and the entry page takes its defaults from that first copy, so an account created after the page loaded is missing until the reload.
3. **Set the viewport first**, at the start of every batch: `resize_window` 402×874. The pane can reset it between calls, and a screenshot from a reset viewport comes back scaled and useless.
4. **Click by text with JavaScript.** `find` misses many Chinese labels on buttons. Use `javascript_tool`:
   `[...document.querySelectorAll('button')].find(b => b.textContent.trim() === '午餐').click()`
5. **Measure, don't eyeball.** One `javascript_tool` call can return everything the checklist in `ui-changes.md` asks for:
   - Entry panel height: `document.querySelector('main > section').getBoundingClientRect().height`. Compare it before and after each interaction.
   - Grid cell heights: `new Set([...document.querySelectorAll('main [role=group] > *')].map(e => e.getBoundingClientRect().height))` should hold one value.
   - Font size, weight and color of an element: `getComputedStyle(el)`.
   - Contrast: compute it from the token hex values in `web/src/styles.css`.
6. **Wait out transitions.** Drawers slide in for about 450ms, and buttons fade. After opening a Drawer, wait about 800ms in JavaScript before clicking or measuring: a click lands where the field was mid-slide, and measurements belong to the old state. To type into a field inside a Drawer, take a fresh ref with `find` after the wait, click it, then `type`. Confirm the text landed by reading the input's `value`.
7. **Screenshot last, small.** One `screenshot` with `scale: 0.5`, or a `zoom` on the region that changed, to confirm the layout. A full-size screenshot costs about four times as much and rarely shows more. Right after a Drawer opens, a screenshot can come back showing the previous frame; when it disagrees with what JavaScript measured, trust the measurement.
8. **Reset the viewport** with `preset: "desktop"` and stop the preview servers when done.

## What the local preview cannot show

The bypass means no request ever meets Cloudflare Access locally, so a change to sign-in, the service worker, or the API client can pass every local check and still break in production (#53: the cached page never reached the Access login, and every `/api` call showed `Failed to fetch`). After deploying such a change, run `curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' https://ledger.azabu-mai.workers.dev/api/bootstrap`: it must print `302` and a `cloudflareaccess.com` login URL. Then ask the user to open the app in a normal (not private) browser window that has used it before.
