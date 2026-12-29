# wipnote-config (mod)

A Claude Code mod that browses and changes harness configuration in a pane. It is a view over `wipnote config`: every read and write is a CLI run, and the mod itself reads and writes no config file.

## What it does

`/config-pane` opens the pane. It has five tabs.

- **Files.** The inventory grouped by scope, each with format, writer and a tracked mark. Selecting a file shows it through `config show`, with secrets already redacted. A JSON file takes one change at a time: `set <key> <json>`, `add <key> <json>`, `remove <key> <json>` or `unset <key>`. A text file has **Edit**, which hands the terminal to `$VISUAL` or `$EDITOR`, or shows the path to open.
- **Permissions.** Allow, ask and deny rules by file with the writer, each deny rule with **Remove**. An input runs `config why <tool>`. **Needed but denied** lists `config why --needed`.
- **Plugins and skills.** Enabled plugins and skill overrides, each with a toggle. A name with a dot has no toggle, because the CLI splits keys on dots.
- **History.** `config log` for the selected file, the diff of a version, and **Roll back** for that file.
- **Findings.** Files that do not load, denied tools that plugin commands need, large global memory, and a permission mode other than auto.

## Every change takes two steps

The pane first runs the command with `--dry-run` and shows the diff. **Confirm** runs it for real and shows the backup path. A refusal is shown as the CLI words it, such as `tracked file requires --tracked`; the pane never adds `--tracked`.

`rollback` has no `--dry-run`, so its preview is `config diff <version> <file>`: what changed since that version, up to the last saved one.

The typed value of a pending change stays in memory only. It is not stored in the session state or shown outside the CLI's filtered diff.

A wipnote with no `config` command gets a pane that says so.

## Files

```
.claude-plugin/plugin.json   manifest (name, types contract)
hooks/hooks.json             { "modules": ["./register.tsx"] }
hooks/register.tsx           hooks: session.start (/config-pane), command.run, ui.render (Pane); what each press calls
hooks/pane.tsx               fallback states, tabs, the pending change
hooks/views/*.tsx            one file per tab, and the pending box
hooks/cli.ts                 runs wipnote config and parses its output
hooks/load.ts                reads the model through the CLI
hooks/model.ts               pure: rules, toggles, findings and summary
hooks/nav.ts                 selection, versions, why, the editor
hooks/change.ts              dry run, confirm, rollback preview
types/index.d.ts             the CLI shapes and the $.state contract
prompt.md                    the line `wipnote claude` appends to the system prompt
tests/*.test.tsx             claude plugin test suites; tests/fixtures is the canned CLI
```

## Run it

`wipnote claude` loads it with every mod in `mods/`; `WIPNOTE_NO_MODS=1` skips the mods. It runs `wipnote` from `PATH`. On its own:

```bash
claude --plugin-dir mods/wipnote-config
```

## Check it

```bash
claude plugin validate mods/wipnote-config
claude plugin test mods/wipnote-config     # 18 tests
```
