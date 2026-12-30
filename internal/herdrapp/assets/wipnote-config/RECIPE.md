# Config

One page for everything Claude Code loads on this machine. It opens with a one-sentence answer and lists what needs you. You can turn plugins, skills and tools on or off, edit files, and go back to an earlier version. The page shows you the exact lines before it writes them.

## What you see

- **Header, 52 px:** the name, a scope control (Everything, You, This project), a search field up to 320 px wide, a refresh button, and the save state. The save state is the quiet text "All saved", or a "Save version" button with the number of changed files.
- **Rail, 200 px:** Overview, Permissions, Plugins, Skills, MCP servers, Hooks, Instructions, Files, History. Each row is 32 px high with a 16 px line icon and a count in `dim`. A section with a finding shows a 6 px `blocked` dot in place of its count. The selected row has a `selected` fill and a 2 px `accent` marker.
- **Page, up to 1080 px wide:** a 22 px headline, 15 px section titles, 36 px rows at 13 px, captions at 11.5 px. Paths, rules and keys use the mono font from `settings()`.
- **Overview:** the headline ("Everything loads. Nothing needs you." or "3 things need you.") and up to five findings with one button each. Then come four cards of 198 px in two columns: tokens loaded every session, tools turned off, usage in the last 7 days, and versions. Each card is a caption, a 30 px number, a bar and one to three lines.
- **Lists:** the name, a note in `dim`, a badge for the file that decides (`You`, `You, local`, `Project` or `Project local`), and the control. Each server and file pair is one group of rules. A page draws 30 rows, then a "Show more" button.
- **Inspector, 420 px, on `chrome`:** the selected thing. A group shows its rules in a virtual list. A text file opens in an editor with line numbers and soft wrap. A settings file is a tree of switches, fields and chips. A version shows its files and their diff.
- **Tray, at the bottom of the page:** a sentence that says what will happen, the file, and the changed lines tinted with `done` and `blocked` at 13%. Cancel and one `accent` button named after the act sit at the right.

From 640 to 1099 px the rail is 56 px of icons with tooltips, and the inspector covers the list with a Back button. Under 640 px the rail is a tab strip that scrolls sideways. The cards are one column there, the tray's buttons sit on their own line, and the header has no save state.

## How it behaves

- **Agent statuses:** it shows none. `working` marks what is not saved, `blocked` marks a problem, `done` marks a finished write.
- **Every change has two steps.** A switch moves to its new place in `working` and the tray rises in 160 ms. The tray pulses while wipnote previews the change. Then its button writes. A refusal shows in wipnote's own words.
- **A file shared through git** is refused first. The tray says so and offers "Change the shared file", which previews again before it writes.
- **After a write** the tray is one line with Undo for 10 seconds. Undo is `wipnote config undo`: it writes the full copy back, secrets included, and refuses when the file changed since. When a write was made and its version was not saved, the line says so and stays until you close it.
- **Leaving an unsaved edit** asks first.
- **Effective state:** a later file wins: your settings, then the project's, then the project's local file. A row that the project decides says "on in this project" or "off in this project".
- **Keys:** `/` searches, arrows move, Enter opens or confirms, Space flips a switch, Escape cancels or goes back, `r` reads again, `cmd-s` sends an edit to the tray. The focused row has an `accent` ring.
- **What moves:** the tray, and pulses while something loads. Nothing else.

## Built from

- **One mod, `mods/wipnote-config`,** no layout. The palette has "Config" (`tab.new` with the mod) and "Config: in a window" (`mod.open`).
- **Props, all optional:** `cli` (the program to run, default `wipnote`), `project` (the folder to read, default the focused space's), `at` (a first state for tests: `section`, `select`, `group`, `version`, `text`, `draft`, `change`).
- **Commands to a shown copy:** `wipnote-config.confirm`, `.cancel`, `.undo`, `.allow`, `.save`, `.refresh`, `.search`.
- **Programs:** `wipnote config` for every read and write, `wipnote usage --json --days 7`, and `open -t` or `xdg-open` for "Open in your editor".
- **Herdr functions:** `exec`, `props`, `spaces`, `focused`, `home`, `appHome`, `settings`, `theme`, `window`, `watchFolder`, `nextCommand`, `checking`.
- **Layers:** each one imports only from those after it. A test fails when one does not.
  1. `main.js` holds the state and routes keys. `frame.js` draws the header, the rail and the tab strip.
  2. `registry.js` lists the sections. Each is `{ id, title, icon, count, list, inspector }` in `sections/`. A new section is one file and one line.
  3. `panels/` holds the tray, the file editor and the settings fields.
  4. `actions.js` says what each control asks for. `flow.js` previews, writes and undoes. Nothing else writes.
  5. `ui/` holds the shared parts, and `ui/kit.js` hands them to a section with the theme filled in. `tokens.js` holds every size, space and color role.
  6. `store.js` reads, caches and watches. `cli.js` runs programs.
  7. `model/` is pure: settings, permissions, servers, instructions, findings, changes, versions, fields, usage and words.
- **First state:** `start.js` applies `at` with the functions the controls use.
- **Art:** 15 line icons, 24 px view box, 1.8 stroke, tinted with the text color.

## Watch out

- **`wipnote config log` prints tab-separated lines** and has no JSON form. Parse the lines.
- **wipnote shows a value only when its key is known to be safe.** Any other value reads as `<hidden: string>`, and every hook command does. Never write text that holds such a mark. When a name could be private, the whole part of the file is hidden, and Overview says so.
- **Two permission rules can read the same** once their arguments are hidden, so a rule is known by its place. "Restore group" is refused for a list that holds one, because the page cannot write it back.
- **A text file with a private path or a credential is not shown.** Its row says so. It is not a finding, because Claude Code reads the file all the same. Its tokens are not counted, and neither are those of a file that an `@import` names.
- **Rollback refuses files in git,** and a version whose hidden values the live file no longer has. The tray shows wipnote's reason.
- **Changed files come from `wipnote config diff <newest version>`.** A file in git counts only when a version holds it.
- **A version names a project by a hash.** `stored` in `wipnote config list --json` gives the name of each file, and the page finds the folder from it.
- **create and replace read a file.** The text waits in the app's `data/wipnote-config` folder and is deleted after the write.
- **Herdr writes `gpui-kit.d.ts` and `jsconfig.json` into each folder it runs or checks.** Work on a copy, or delete them before you commit. The mod runs without them.
- **Rows of a virtual list take no handlers.** Use `on_item_click`, and put buttons outside the list.
- **Text states cannot be made in `render`.** Make them in the press that needs them.
- **Drawing has a time limit.** Sixty rows with a button each passed it on a busy machine, and Herdr then kept the last picture. That is why a page draws 30 rows.
- **Limits:** a list shows 12 chips, then a count. Usage is read at most every 30 minutes and only while the window is visible. Tokens are characters divided by four.
- **It assumes** `wipnote` with the `config` command on the PATH.

## Done when

- `herdr-app check mods/wipnote-config` passes, and `go test ./internal/herdrapp` passes. It runs `node --test tests/*.test.mjs` with `WIPNOTE_CLI` set to a fresh build, so `tests/live.test.mjs` drives the page against the real commands on test files.
- A plugin switch raises the tray and changes no file. Cancel leaves every file as it was.
- The tray's button changes one line. Undo brings the value back.
- "Restore group" on a server with 74 rules writes the list once and leaves the other rules in place.
- A text edit, one settings field, a new file and a delete each work through the tray, and each can be undone.
- A plugin that is off for you and on in the project reads On, with "on in this project".
- The header and the rail or tab strip stay in place while the page scrolls, at 1280, 900 and 480 px.
