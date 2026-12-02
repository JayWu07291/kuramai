# Design board

How a design ticket works on the Claude Design board. The Design type's own `SKILL.md` carries the mechanics (the index, reading, publishing); this doc adds what this repo needs.

- **Board**: 「Kuramai iPhone 畫面結構和跳轉方案」, https://claude.ai/artifact/8KDKsfYiiAUPwKfCKZNRVP (slug `3b3af44b-c310-452d-b440-6a3651d07016`).
- **Design System**: 「Kuramai iPhone」, https://claude.ai/artifact/YXsQBuKq9FXrUQ6dHP9Rik. It is not the account default, so name it in every design request.

## Files

One page per area. An area's screen is one component that draws every state from its props; each state is a small artboard that imports it.

| File | Holds |
|---|---|
| `K<Area>.dc.html` | The area's screen, every state: `KHome` 明細區, `KEntry` and `KCategories` 記帳區, `KAcct` 帳戶區, `KStats` 統計區 |
| `K<Area>-<state>-dark.dc.html` | One state's artboard: a `dc-import` of the screen with that state's props |
| `K<Area>Motion.dc.html` | The area's motion table |
| Other `K*.dc.html` | Parts the screens import: rows, keypad, empty state |
| `<area>-data.js`, `*.css` | Sample data and styles |
| Page 「共用畫面」 | The first-round screens of areas not yet polished, such as settings and search |

## Reading

- Read the type's `SKILL.md` once per session.
- Read `project/canvas.json`, then only the files of the ticket's area. The screen components are large: search one for the part you change and read that range.
- Read the Design System's `README.md` once per session, and its `tokens.json` only when a color or size changes.

## Changing the board

- Change a file with Edit, all of a round's edits in one message, then send one `publish_files` with only the changed files. A small text change to one file is one `edit_version` call.
- Write a script only to generate many similar new files, such as one artboard per state. Every other change is an Edit on the file itself.
- Draw dark artboards only (the user's decision of 2026-12-02).

## Checking a round

The type checks only when the user asks; this user asks for one check per round (#368):

1. Make the round's changes and publish once.
2. Check every artboard the round changed, with one `browser_batch` per page: open `<board url>#artboard-<file name without .dc.html>`, or `#play-<…>` for an interaction the round changed, wait for the load, act, zoom.
3. Fix what the check found, publish once more, and report. The fix gets no second check.

Load `browser_batch` in the first ToolSearch with the Chrome core set, and use one tab for the whole session.
