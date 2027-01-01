# wipnote in Claude project threads

A Claude project runs each thread as a Claude Code cloud session in a cloud
environment. A thread reads the repository, but it does not load all of the
repository's Claude Code setup. This guide lists what a thread loads and how to
add wipnote to it.

## What a project thread loads

| Loads in a thread | Does not load in a thread |
|---|---|
| `CLAUDE.md` and `.claude/CLAUDE.md` | `.mcp.json` servers |
| `.claude/rules/` files (path-specific rules not at the start) | hooks in `.claude/settings.json` |
| repo skills, agents and commands under `.claude/` (exceptions below) | permission rules in `.claude/settings.json` |
| Project instructions (Project settings > General > Project instructions) | `env` in `.claude/settings.json` |
| Plugins enabled for your claude.ai account at claude.ai/customize/plugins | |
| Tools the cloud environment's setup script installs | |

A thread does not load repository skills, agents or commands in cases such as
these:

- The thread started before October 1, 2026.
- A repository name other than `.github` or `.permissions` starts with a dot,
  and the thread started before December 8, 2026.
- The environment is self-hosted. Add them to the runner image.

The Claude projects page does not say whether plugins enabled in a
repository's settings load, so do not count on them.

Source: the Claude Code docs page on Claude projects
(<https://code.claude.com/docs/en/claude-projects>, checked 2026-12-30).
Re-check it when this table looks wrong: the contract can change without notice.

## The four parts wipnote needs

| Part | What it is | How to add it |
|---|---|---|
| binary | `wipnote` on `PATH` | the setup script that `wipnote cloud env export` writes |
| plugin | the wipnote plugin | claude.ai/customize/plugins |
| hooks | the plugin's hooks, run in this session | come with the plugin; they call the binary, so add the binary first |
| rules | a file the thread loads that names wipnote | `.claude/rules/wipnote.md` in the repository |

`wipnote doctor --project-thread` checks all four (see below).

### 1. Install the binary with the setup script

`wipnote` writes the setup script for you. Run these on your own machine, in
the project:

```bash
wipnote cloud env write              # read the project, store one definition
wipnote cloud env show               # the steps to create the environment, for Claude, Codex and Antigravity
wipnote cloud env export ~/cloud     # write the setup script and the variables file
```

Then follow the steps that `show` prints. Create the environment in your cloud app.

**What `write` reads.** It reads `go.mod` in every module and `package.json`
with its `package-lock.json`. It reads the install steps and plain variables of
the CI workflows that run for a change. It also reads shellcheck directives in
shell scripts. It prints
what it could not cover, such as a variable that CI fills from a secret.

**The definition** is `cloud-environment.yaml` in the project's wipnote store
(`wipnote status` prints where that is). It holds the name, the network level,
extra hosts, variables, setup steps and checks. Edit it freely: the next `write`
keeps what you changed, added or deleted and prints what it changed itself. It
does not keep your comments. After a change, export again and load the script
again, because the environment keeps its own copy.

**No secrets.** Anyone who uses the environment can read its variables and its
script. The commands refuse a value that looks like a secret and name only its
variable. Use the environment's own secret settings instead.

**The setup script** always exits 0, because a non-zero exit can stop the
session from starting. Each step has 120 seconds. Its exit code and seconds go
to `/var/tmp/wipnote-cloud-setup.txt`, and its output goes to
`/var/tmp/wipnote-setup-<step>.log`. The script sets the variables itself, since
the environment sets them only after the script runs. Claude saves the result as a
snapshot when the whole script takes less than about five minutes, and later
sessions skip it.

**The wipnote installer.** The last step runs `scripts/cloud-env-setup.sh`. It
installs one pinned wipnote release (the binary and its bundled plugin trees).
The release comes from the project's GitHub release assets, which
`scripts/install.sh` also uses. The step checks the tarball against the release's checksums file. It needs no
secrets.

- **Pinned.** The version is `WIPNOTE_PIN` at the top of the script. Each
  release moves it. `WIPNOTE_VERSION=X.Y.Z` overrides it. The script refuses `latest`.
- **Idempotent.** A second run downloads nothing when the recorded version, the
  version the binary reports and the plugin tree all match the pin. Otherwise
  it reinstalls.
- **Bounded.** Each download has a 15 s connect timeout and a 300 s limit, so a
  stalled host cannot hang the environment start.
- **Never blocks startup.** Run on its own, it prints why an install failed and
  exits 0. The generated script sets `WIPNOTE_SETUP_STRICT=1`, so the report
  shows the failed step, and still exits 0 itself.
- **Where it installs.** The plugin trees go in `~/.local/share/wipnote`.
  Root installs the binary in `/usr/local/bin`. Other users install it in
  `~/.local/bin`. If that directory is outside `PATH`, the script uses
  `sudo -n` to copy the binary into `/usr/local/bin`. If `PATH` selects another
  version, the step fails and logs both versions.

### 2. Enable the plugin at claude.ai/customize/plugins

Enable the `wipnote` plugin for your claude.ai account at
<https://claude.ai/customize/plugins>. Cloud threads that Claude starts load
the plugins enabled there. The plugin brings wipnote's hooks and agents.

If `wipnote` is not in the list, add its marketplace first:

1. Click **Add**, then **Add marketplace**.
2. Choose **Add from a repository** and enter `shakestzd/wipnote`.
3. Add the `wipnote` plugin from that marketplace.

Your organization can limit which marketplaces you may add. The steps come from
[Use plugins in Claude](https://support.claude.com/en/articles/13837440-use-plugins-in-claude),
read on 2026-12-31.

Start a new thread after enabling the plugin.

### 3. Add a rule the thread loads

At startup, threads load `.claude/rules/**/*.md` files without `paths` in their front matter.
A `CLAUDE.md` that already names wipnote is enough. Otherwise
commit `.claude/rules/wipnote.md`:

```markdown
# wipnote

This repository tracks work with wipnote. Work items, plans and delegations
live in `.wipnote/` and are the source of truth.

- Run `wipnote help --compact` for the CLI reference.
- Before starting work, find or create the work item and claim it.
- In a Claude project thread, run `wipnote doctor --project-thread` first and
  follow the fix it names for any missing part.
- Delegate one-shot calls with `wipnote delegate run -- <codex exec|claude -p ...>`.
```

For a plan's context, paste the output of
`wipnote plan project-instructions <plan-id>` into Project settings > General >
Project instructions. The plan in `.wipnote/` stays canonical. The project
holds a copy, so paste it again after the plan changes.

### 4. Check the thread with the doctor

```bash
wipnote doctor --project-thread
```

It prints one line per part: `pass`, `fail`, or `warn` when it cannot tell. Under
each `fail` or `warn` stands the fix. It exits non-zero only on a `fail`. It only
reads and changes nothing.

```text
pass  binary: ~/.local/bin/wipnote
fail  plugin: the wipnote plugin is not installed
        fix: enable the wipnote plugin for your claude.ai account at claude.ai/customize/plugins
fail  hooks: no wipnote hook is recorded for this session (.wipnote/.active-session does not name it)
        fix: enable the wipnote plugin at claude.ai/customize/plugins and start a new thread; (...)
pass  rules: .claude/rules/wipnote.md names wipnote
```

How it decides each part:

- **binary**: `wipnote` is on `PATH`.
- **plugin**: any one of these passes:
  - Claude Code loaded it (`CLAUDE_PLUGIN_ROOT` points at it).
  - `~/.claude/plugins/installed_plugins.json` records a `wipnote@<marketplace>`
    install, and `enabledPlugins` in `~/.claude/settings.json` sets it to `true`.
  - claude.ai synced it to `~/.claude/plugins/synced/`, and your settings do not
    set `wipnote@synced` to `false`.
  - The hooks ran.

  A marketplace clone or a cached copy with no enabled install does not count.
- **hooks**: the SessionStart hook ran for this session, so
  `.wipnote/.active-session` names it. Sessions share that file, so another
  session that starts later can hide this one. The doctor checks only
  SessionStart, and every other hook depends on it. Without a session id from
  Claude Code it cannot tell, and warns.
- **rules**: `CLAUDE.md`, `.claude/CLAUDE.md` or a `.claude/rules/**/*.md` names
  wipnote. The doctor skips path-specific rules and does not follow `@` imports.

## Delegation in a thread

A thread has no herdr, so `wipnote delegate run` runs headless. Its record does
not depend on hooks. The run folder under `.wipnote/delegate/runs/` holds the
answer and exit files. `delegate run` itself opens and closes the ledger row in
`.wipnote/delegations-ledger.html`. `delegate view <run-id>` reads the run
back. For an interactive worker, `delegate wait` ends on the worker's
result file and `delegate result` prints it, with no hook event needed. Starting
an interactive worker (`delegate spawn`) needs herdr panes, which a thread does
not have.

Without the hooks, a thread loses session tracking, prompt and tool events,
and automatic attribution of work to the claimed item. The binary and the
ledger keep working.

## See also

- `docs/design/delegate.md`: the delegate design, including decision R (result
  files) that keeps delegation correct without hooks.
- `scripts/install.sh`: the interactive installer for a workstation.
