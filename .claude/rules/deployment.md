---
paths:
  - "scripts/**"
  - "plugin/.claude-plugin/**"
  - ".goreleaser.yml"
---

# Deployment & Release Rules

**CRITICAL: Use `./scripts/deploy-all.sh` or `/deploy` for all deployment operations.**

## One Install Step, Two Outputs

The last step of the deploy script runs `wipnote build`. That one command updates both parts of the local install.

| Component | Location | Mechanism |
|-----------|----------|-----------|
| **CLI binary** | `~/.local/bin/wipnote` (copy, plus a `wn` symlink) | `wipnote build` |
| **Bundled trees** | `~/.local/share/wipnote/{plugin,codex-marketplace,antigravity-extension,mods}` | `wipnote build` mirrors them from the source checkout |

`wipnote build` also writes `~/.local/share/wipnote/.binary-version`. The script runs it as `go run ./cmd/wipnote build`, so it needs no wipnote binary already on `PATH`.

### How Claude Code Loads the Plugin

`wipnote claude` resolves the bundled plugin tree and passes it to Claude Code with `--plugin-dir`. It passes the `mods` tree as a second `--plugin-dir`. The tree lookup order is in `resolveSharedTreePath` (`cmd/wipnote/share_paths.go`):

1. Check the env override `WIPNOTE_PLUGIN_DIR` (the mods tree uses `WIPNOTE_MODS_DIR`).
2. `~/.local/share/wipnote/<tree>/`, which `wipnote build` and the curl installer fill.
3. `<prefix>/share/wipnote/<tree>/` next to the binary, which Homebrew fills.
4. Fall back to the source checkout, found by walking up from the current directory to `go.mod`.

The mods tree differs in two ways (`cmd/wipnote/mods.go`). Without an override, a `mods/` folder beside the plugin tree in use comes first. `WIPNOTE_NO_MODS=1` loads none.

The launcher reads the new trees on its next run. No plugin reinstall is needed.

`wipnote claude --dev` passes the in-tree `plugin/` directory instead. In dev mode the launcher first tries to remove any marketplace wipnote plugin, because a stale install can shadow `--plugin-dir`. It warns and continues if that fails.

### Marketplace Installs

The deploy script no longer pulls a marketplace clone, and it no longer runs `claude plugin uninstall` or `claude plugin install`. The repo still ships `.claude-plugin/marketplace.json`, and the script bumps its version on each release. The launcher code still treats marketplace installs as legacy and cleans them up in dev mode. Do not add marketplace steps back to the deploy script.

### Why Copy (Not Symlink) for the CLI

`wipnote build` builds to a temp file and renames it over `~/.local/bin/wipnote`. A symlink would make every project use the live dev binary. That is dangerous if the dev tree has a broken build mid-refactor. The copy keeps "wipnote I am building" apart from "wipnote I rely on."

## Using the Deployment Script

```bash
# Recommended: one command, fully automated
./scripts/deploy-all.sh 1.0.0 --no-confirm

# Or via slash command:
/deploy 1.0.0
```

The script needs a version in `X.Y.Z` form, except with `--build-only` or `--docs-only`.

**It pushes from `main` only.** On any other branch or a detached HEAD it stops before the gates, and `--no-confirm` does not override that. Only `--dry-run` and `--build-only` run elsewhere, because neither pushes.

It asks for confirmation when `cmd/`, `internal/`, `go.mod`, `plugin/hooks/hooks.json`, `plugin/.claude-plugin/` or `CHANGELOG.md` has uncommitted changes. It does not look at the other modules, such as `core/`. `--no-confirm` skips that prompt.

**What the Script Does:**
1. **Quality gates** — `go build`, `go vet`, `go test -short` and `wipnote plugin check-ports`.
2. **Changelog** — Moves the entries under `## [Unreleased]` in `CHANGELOG.md` below a dated heading for the new version. It skips this step when the version already has a heading. Otherwise it stops if `## [Unreleased]` is missing.
3. **Cloud installer pin** — Moves `WIPNOTE_PIN` in `scripts/cloud-env-setup.sh` to the new version. It stops if that line is missing. Until the GitHub Release has its files, a new cloud environment starts without wipnote.
4. **Version bump** — Updates `plugin/.claude-plugin/plugin.json`, `packages/plugin-core/manifest.json` and `.claude-plugin/marketplace.json`.
5. **Port trees** — Runs `wipnote plugin build-ports` to regenerate the Codex and Antigravity trees. This happens only when the version changes.
6. **Release commit** — Commits `release: vX.Y.Z` with only the version files, `CHANGELOG.md`, `scripts/cloud-env-setup.sh` and the port trees. With nothing to commit, as on a rerun, it uses the current commit. Any other staged file stays staged. If the commit touches another path, for example through a commit hook, the script stops before it tags or pushes. It undoes that commit unless `HEAD` has moved, and then it prints how to remove it.
7. **Git push** — Tags the checked commit `vX.Y.Z`, then pushes that commit to `main` together with the tag. The push is atomic: both land or neither does. No other tag is pushed.
8. **GitHub Release** — The tag triggers GoReleaser through `release-go.yml`. The script builds no cross-platform binaries itself.
9. **Local install** — `wipnote build` installs the binary and mirrors the bundled trees.

**Available Flags:**
- `--no-confirm` — Skip confirmation prompts (recommended for AI)
- `--docs-only` — Commit the files under `docs/`, `README.md` and `CHANGELOG.md` that are already staged, then push, with no tag or release. It commits each file whole, so unstaged edits in a staged file go out too. The quality gates still run. Pass no version with it, because a new version still edits the version files and port trees
- `--build-only` — Run the quality gates only
- `--dry-run` — Show what would happen without executing

Run the script on a host install, not inside the devcontainer.

## Version Numbering

Semantic Versioning: **MAJOR.MINOR.PATCH**
- Patch (X.Y.Z+1): Bug fixes
- Minor (X.Y+1.0): New features (backward compatible)
- Major (X+1.0.0): Breaking changes

**Version file:** `plugin/.claude-plugin/plugin.json`

## Post-Deployment Verification

```bash
# CI pipelines
gh run list --workflow=ci.yml --limit 1
gh run list --workflow=release-go.yml --limit 1

# Installed versions match
grep '"version"' plugin/.claude-plugin/plugin.json
cat ~/.local/share/wipnote/.binary-version
```

## Rollback

1. Release the fix as the next patch version.
2. If you caught it quickly, also hide the bad release: `gh release delete vX.Y.Z`. That leaves the tag on origin and in your clone, so never deploy the same version again.
