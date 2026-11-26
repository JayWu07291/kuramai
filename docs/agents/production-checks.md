# Production checks

What the local run cannot show. Read this when a change touches sign-in: `auth/`, the URL scheme, or the Access settings.

## Native app sign-in

The login package's tests run against a fake Access (`auth/fake_access_test.go`), and the local Worker skips Access (`ACCESS_DEV_BYPASS`). Only real Access shows what Access itself enforces: the `allowed_uris` of the environment, the token lifetimes, and whether a rotated refresh token dies at once. After such a change:

1. `curl -s https://kuramai-test.azabu-mai.workers.dev/.well-known/oauth-authorization-server` must print JSON with `"code_challenge_methods_supported":["S256"]`.
2. Build the 「測試」 app (`docs/agents/workflow.md`) and ask the user to check on the iPhone: browser sign-in returns to the app; a reopened app needs no sign-in; 登出 asks for sign-in again.
