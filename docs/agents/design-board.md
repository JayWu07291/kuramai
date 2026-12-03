# Design board

How a design ticket works on the Claude Design board. The Design type's own `SKILL.md` carries the mechanics; this doc adds what this repo needs. A **turn** runs from one message of the user's to the reply; the board's 「第 N 輪」 titles are design rounds, not turns.

- **Board**: 「Kuramai iPhone 畫面結構和跳轉方案」, https://claude.ai/artifact/8KDKsfYiiAUPwKfCKZNRVP (slug `3b3af44b-c310-452d-b440-6a3651d07016`).
- **Design System**: 「Kuramai iPhone」, https://claude.ai/artifact/YXsQBuKq9FXrUQ6dHP9Rik. It is not the account default, so name it in every design request.

## Files

Each area has a page. Its screen is one component that holds the state and draws every state from its props through its parts; each state is a small artboard that imports the screen.

| File | Holds |
|---|---|
| `K<Area>.dc.html` | The area's screen: state, logic, the layers too small to split, and the artboard of its default state: `KHome` 明細區, `KEntry` and `KCategories` 記帳區, `KAcct` 帳戶區, `KStats` 統計區 |
| `K<Area><Part>.dc.html`, except the files of the rows below | One or more whole layers of the screen, e.g. `KHomeTop` 頂欄, `KStatsBody` the scrolling tab, `KAcctSheet` 期初餘額、盤點、賣出. Its caption, shown when it stands alone on the board, names what it holds |
| `K<Area>-<state>-dark.dc.html` | Each other state's artboard: a `dc-import` of the screen with that state's props |
| `K<Area>Motion.dc.html` | The area's motion table |
| `KRows`, `KAcctRows`, `KKeypad`, `KEmpty` | Parts that take their own props, not `v`: rows, keypad, empty state |
| `<area>-data.js`, `*.css` | Sample data and styles; several areas load some of them |
| `ds/kuramai/` | The board's installed copy of the Design System |
| Page 「共用畫面」 (with `data.js`), `EntryR*` | Earlier rounds; no `K*` file imports them |

The parts of a screen:

- The screen returns its values as `out` and passes them to every part as `v`; a part draws `v`. `KAcctForm`, `KAcctSheet`, `KStatsBudget`, `KStatsForm` and `KStatsSheet` compute their own values from `v.ctx`, which carries the screen's logic as `host`.
- A part is always imported, and its layers' `sc-if` sits inside it, so its file loads with the screen.
- The import wraps a part in a plain `div`, so a part holds whole layers that are absolutely positioned in the screen's root.
- A part's elements mount after the screen. Code that needs one of them at mount runs from its `ref`, as `KHome`'s `scrollRef` does.

## Reading

- Read the type's `SKILL.md` and the Design System's `README.md` once per session; read its `tokens.json` only when a color or size changes.
- Read only the files of the ticket's area: the part you change, and the range of its screen that computes the values it draws (search the screen for the value's name).
- `artifact-type/dc-runtime.js` is minified: each line is long, so a line range does not limit what comes back. Download it once. Claude Code: `read_file` with `path` and no `offset` or `limit` saves the whole file under the scratchpad (`artifact-files/<slug>/artifact-type/dc-runtime.js`) and returns only its path. Antigravity: untested; check that the result is a saved file, not the text. Then take only about 200 characters around a name: `rg -o '.{0,200}<name>.{0,200}' <file>`.

## The `prototype` skill

On a design ticket the board is the output of `prototype`'s UI branch. Edit the board's files and publish them as below. Do not add a local route, and do not open a throwaway branch.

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
