# Production and iPhone checks

What the local preview cannot show. Read this when a change touches sign-in, the service worker, the API client, or a layout that differs on the iPhone home-screen app.

## Deploying

Merging to `main` does not deploy: the `ledger` Worker is no longer connected to Workers Builds, so changes that do not touch the old PWA or Worker cost no build. To ship a change to them, deploy by hand from an up-to-date `main`: `pnpm exec wrangler deploy` (its `build.command` builds `web/dist` first).

## Cloudflare Access

Locally the `.dev.vars` bypass means no request ever meets Cloudflare Access, so a change to sign-in, the service worker, or the API client can pass every local check and still break in production (#53: the cached page never reached the Access login, and every `/api` call showed `Failed to fetch`).

After deploying such a change, run:

```bash
curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' https://ledger.azabu-mai.workers.dev/api/bootstrap
```

It must print `302` and a `cloudflareaccess.com` login URL. Then ask the user to open the app in a normal (not private) window that has used it before.

## iPhone home-screen app

It behaves differently from any desktop browser, and only the user can see it. For a bug that shows only there, ship a **diagnostic build** instead of a guessed fix: put the candidate fixes behind a temporary switch in the Settings page (stored in `localStorage`, applied before first paint, reload on change), deploy once, and let the user report which variant works. Then replace the switch with the winner. #69 took two guessed fixes that both failed, then one diagnostic build (#81) that settled it (#82).

Facts from #69, tested on iOS 27.0.1:
- `apple-mobile-web-app-status-bar-style` has no effect since iOS 26: the home-screen app always draws under the status bar.
- iOS 27 blurs a band from the top edge to well below the status bar. Only a solid header that starts at the top edge and sticks there keeps the title row sharp: the `page-header` utility in `web/src/styles.css`. A separate fixed colour bar at the top does not help.
