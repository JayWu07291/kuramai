# Production and iPhone checks

What the local preview cannot show. Read this when a change touches sign-in, the service worker, the API client, or a layout that differs on the iPhone home-screen app.

## Deploying

Merging to `main` does not deploy the `ledger` Worker. Deploy it by hand, following "Deploying" in `docs/agents/cloudflare-cli.md`, then run the checks below.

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

## Native app sign-in

The login package's tests run against a fake Access (`auth/fake_access_test.go`). Only real Access shows what Access itself enforces: the `allowed_uris` of the environment, the token lifetimes, and whether a rotated refresh token dies at once. After a change to `auth/` or the URL scheme:

1. `curl -s https://kuramai-test.azabu-mai.workers.dev/.well-known/oauth-authorization-server` must print JSON with `"code_challenge_methods_supported":["S256"]`.
2. Build the 「測試」 app (`docs/agents/workflow.md`) and ask the user to check on the iPhone: browser sign-in returns to the app; a reopened app needs no sign-in; 登出 asks for sign-in again.
