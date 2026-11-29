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

The launcher reads the new trees on its next run. No plugin reinstall is needed.

`wipnote claude --dev` passes the in-tree `plugin/` directory instead. In dev mode the launcher first removes any marketplace wipnote plugin, so a stale install cannot shadow `--plugin-dir`.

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

The script expects a version in `X.Y.Z` form. It asks for confirmation if you are not on `main` or when source files are uncommitted. `--no-confirm` skips those prompts.

**What the Script Does:**
1. **Quality gates** — `go build`, `go vet`, `go test -short`, an isolated `TestSQLiteContentionStress` run (`-count=3`), and `wipnote plugin check-ports`.
2. **Version bump** — Updates `plugin/.claude-plugin/plugin.json`, `packages/plugin-core/manifest.json` and `.claude-plugin/marketplace.json`.
3. **Port trees** — Runs `wipnote plugin build-ports` to regenerate the Codex and Antigravity trees. This happens only when the version changes.
4. **Git push** — Commits `release: vX.Y.Z`, tags `vX.Y.Z`, and pushes `main` plus that one tag to origin.
5. **GitHub Release** — The tag triggers GoReleaser through `release-go.yml`. The script builds no cross-platform binaries itself.
6. **Local install** — `wipnote build` installs the binary and mirrors the bundled trees.

**Available Flags:**
- `--no-confirm` — Skip confirmation prompts (recommended for AI)
- `--docs-only` — Commit and push only, with no tag or release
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

1. Bump to next patch version with the fix
2. Or delete the release: `gh release delete v1.0.0` (if caught quickly)
3. Re-deploy the corrected version
