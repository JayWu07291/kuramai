# Design system: updating the artifact

The Ledger design system (https://claude.ai/artifact/QGDPoYMp9TDNWiGEaYJjsw) is an artifact made from the Design System type. Its content is files under `project/`; the type owns everything else. Follow these steps in order when `ui-changes.md` calls for an update.

Write what a screen looks like: tokens, sizes, spacing, states, copy patterns, the order of rows. Leave out what it does (which accounts allow which currency, sort order, offline and server rules): that belongs to `GLOSSARY.md`, the issue and the tests, and a copy here goes stale with every feature.

1. **Read the live version.** First `read` the url with no `path`, once per conversation. It is the only call that counts: a read with `paths` and a `list` of the files both leave a later publish refused with "you haven't viewed the latest version". The reply carries about 9 KB of the type's own instructions; this doc already covers what you need from them. Then `read` each file you will change with `paths`. The files are saved under your scratchpad, at `artifact-files/<artifact id>/project/...`.
2. **Edit the saved copies** with the Edit or Write tool. A new showcase card is `project/components/<Name>/README.md` plus `preview.html`; copy the shape of `AccountRow`. A publish's `edits` option is refused while a file-edit hook is configured, so edit the files first. The saved copies can have CRLF line endings: a script doing string replacement must normalize them first, while the Edit tool matches either way.
3. **Publish the content files in one call.** Pass `url`, `root` = the saved `artifact-files/<artifact id>` folder, `file_path` = the **absolute** path of one changed file, and `files` = the others, mapped `"project/<path>": "project/<path>"`. `files` without `file_path` publishes nothing.
4. **Publish the index last, alone.** `project/design-system.json` is about 11 KB, mostly icon asset records. Read it only now, and only if this session has not published it yet; when this session published the last version, its saved copy is current, so edit that. Change only `lastChange` (`by`: JayWu07291, `at`: now, `via`: `Claude Code · JayWu07291/kuramai@<branch>`, `note`: what changed) with the Edit tool, and publish it as the `file_path` of its own call, without `edits`.
5. **List the changed files in the PR body.**

Icons: the codes a category can use live in `worker/src/category-style.ts`. An icon SVG is an uploaded asset recorded in the index's `assetGroups.Icons`, not a file.
