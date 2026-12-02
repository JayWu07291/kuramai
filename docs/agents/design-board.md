# Design board

How a design ticket works on the Claude Design board. The Design type's own `SKILL.md` carries the mechanics; this doc adds what this repo needs. A **turn** runs from one message of the user's to the reply; the board's 「第 N 輪」 titles are design rounds, not turns.

- **Board**: 「Kuramai iPhone 畫面結構和跳轉方案」, https://claude.ai/artifact/8KDKsfYiiAUPwKfCKZNRVP (slug `3b3af44b-c310-452d-b440-6a3651d07016`).
- **Design System**: 「Kuramai iPhone」, https://claude.ai/artifact/YXsQBuKq9FXrUQ6dHP9Rik. It is not the account default, so name it in every design request.

## Files

Each area has a page. Its screen is one component that draws every state from its props; each state is a small artboard that imports it.

| File | Holds |
|---|---|
| `K<Area>.dc.html` | The area's screen, every state, and the artboard of its default state: `KHome` 明細區, `KEntry` and `KCategories` 記帳區, `KAcct` 帳戶區, `KStats` 統計區 |
| `K<Area>-<state>-dark.dc.html` | Each other state's artboard: a `dc-import` of the screen with that state's props |
| `K<Area>Motion.dc.html` | The area's motion table |
| Other `K*.dc.html` | Parts the screens import: rows, keypad, empty state |
| `<area>-data.js`, `*.css` | Sample data and styles; several areas load some of them |
| `ds/kuramai/` | The board's installed copy of the Design System |
| Page 「共用畫面」 (with `data.js`), `EntryR*` | Earlier rounds; no `K*` file imports them |

## Reading

- Read the type's `SKILL.md` and the Design System's `README.md` once per session; read its `tokens.json` only when a color or size changes.
- Read only the files of the ticket's area. The screen components are large: search one for the part you change and read that range.

## Changing the board

- Change a file with Edit, all of a turn's edits in one message, then publish once with only the changed files. A small text change to one file is one `edit_version` call, where the tool is offered; read that file again before its next Edit.
- Write a script only to generate many similar new files, such as one artboard per state. Every other change is an Edit on the file itself.
- Draw dark artboards only.

## Checking a turn

The type checks only when the user asks; the user asks for one check per turn (#368):

1. Make the turn's changes and publish once.
2. List the artboards to check: each changed file that is an artboard (a screen file is one), and every artboard that loads a changed file, directly or through the files that import it. Search the board for `name="<component>"`, `src="<file>"` and `href="<file>"`, then search `name="<…>"` for each file found, until a search finds nothing new. `KEntry`, `KRows`, `KEmpty`, `KKeypad` and some data and style files reach other areas this way.
3. Check them all in one `browser_batch`: for each, open `<board url>#artboard-<file name without .dc.html>`, or `#play-<the same name>` for an interaction the turn changed, then wait for the load, act and zoom.
4. Fix what the check found, publish once more, and report.

Load `browser_batch` in the first ToolSearch with the Chrome core set, and use one tab for the whole session.
