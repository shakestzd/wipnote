#!/usr/bin/env bash
set -euo pipefail

# deploy-all.sh — wipnote release pipeline (host production only)
#
# Run on a host install (bar metal / VM), not inside the devcontainer.
# The devcontainer is a development/test environment; releases are cut from
# a clean host checkout where credentials and signing keys are available.
#
# Usage:
#   ./scripts/deploy-all.sh VERSION [FLAGS]
#
# Flags:
#   --no-confirm    Skip all confirmation prompts
#   --dry-run       Show what would happen without executing
#   --build-only    Only run quality gates (skip git/release)
#   --docs-only     Commit only the staged docs/, README.md and CHANGELOG.md,
#                   then push (no tag or release)
#
# The GitHub Actions workflow (release-go.yml) handles GoReleaser
# automatically when a v* tag is pushed — this script does NOT
# build cross-platform binaries locally.

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
PLUGIN_JSON="$PROJECT_ROOT/plugin/.claude-plugin/plugin.json"
MANIFEST_JSON="$PROJECT_ROOT/packages/plugin-core/manifest.json"
MARKETPLACE_JSON="$PROJECT_ROOT/.claude-plugin/marketplace.json"
CHANGELOG="$PROJECT_ROOT/CHANGELOG.md"
CLOUD_SETUP="$PROJECT_ROOT/scripts/cloud-env-setup.sh"
GO_DIR="$PROJECT_ROOT"
. "$SCRIPT_DIR/release-commit.sh"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
CYAN='\033[0;36m'
NC='\033[0m'

# Parse arguments
VERSION=""
NO_CONFIRM=false
DRY_RUN=false
BUILD_ONLY=false
DOCS_ONLY=false

for arg in "$@"; do
    case "$arg" in
        --no-confirm) NO_CONFIRM=true ;;
        --dry-run) DRY_RUN=true ;;
        --build-only) BUILD_ONLY=true ;;
        --docs-only) DOCS_ONLY=true ;;
        --help|-h)
            echo "Usage: $0 VERSION [--no-confirm] [--dry-run] [--build-only] [--docs-only]"
            echo ""
            echo "  VERSION       Semantic version (e.g., 0.41.0)"
            echo "  --no-confirm  Skip confirmation prompts"
            echo "  --dry-run     Show what would happen"
            echo "  --build-only  Only run quality gates"
            echo "  --docs-only   Commit only staged docs, README.md, CHANGELOG.md and push"
            exit 0
            ;;
        *)
            if [[ -z "$VERSION" && "$arg" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
                VERSION="$arg"
            elif [[ -z "$VERSION" && ! "$arg" =~ ^-- ]]; then
                echo -e "${RED}Invalid version: $arg (expected X.Y.Z)${NC}" >&2
                exit 1
            fi
            ;;
    esac
done

confirm() {
    if $NO_CONFIRM || $DRY_RUN; then return 0; fi
    read -p "  $1 [y/N] " -n 1 -r
    echo
    [[ $REPLY =~ ^[Yy]$ ]]
}

step() {
    echo -e "${CYAN}▸ $1${NC}"
}

ok() {
    echo -e "  ${GREEN}✓ $1${NC}"
}

warn() {
    echo -e "  ${YELLOW}⚠ $1${NC}"
}

fail() {
    echo -e "  ${RED}✗ $1${NC}" >&2
    exit 1
}

# ── Pre-flight checks ─────────────────────────────────────────

step "Pre-flight checks"

cd "$PROJECT_ROOT"

# Must be in project root
if [[ ! -f "$PLUGIN_JSON" ]]; then
    fail "Not in project root (missing $PLUGIN_JSON)"
fi

# Check current version
CURRENT_VERSION=$(grep '"version"' "$PLUGIN_JSON" | sed 's/.*"version": *"\([^"]*\)".*/\1/')
ok "Current version: $CURRENT_VERSION"

if [[ -z "$VERSION" && ! $BUILD_ONLY == true && ! $DOCS_ONLY == true ]]; then
    fail "VERSION required. Usage: $0 VERSION [--no-confirm]"
fi

if [[ -n "$VERSION" ]]; then
    ok "Target version: $VERSION"
fi

# Check git state
BRANCH=$(git branch --show-current)
if [[ "$BRANCH" != "main" ]]; then
    # A push sends the checked-out commit to origin/main, so off main it would
    # publish that branch's commits. No flag or prompt overrides this.
    if ! $DRY_RUN && ! $BUILD_ONLY; then
        ON="branch $BRANCH"
        [[ -n "$BRANCH" ]] || ON="a detached HEAD"
        fail "Pushes run from main only, and this is $ON. Switch to main, or use --dry-run or --build-only."
    fi
    warn "Not on main branch (on: $BRANCH)"
fi

if [[ -n "$(git status --porcelain -- cmd/ internal/ go.mod plugin/hooks/hooks.json plugin/.claude-plugin CHANGELOG.md)" ]]; then
    warn "Uncommitted changes in source files"
    git status --short -- cmd/ internal/ go.mod plugin/hooks plugin/.claude-plugin CHANGELOG.md
    if ! confirm "Continue anyway?"; then exit 1; fi
fi

# ── Quality gates ──────────────────────────────────────────────

step "Quality gates"

if $DRY_RUN; then
    ok "[dry-run] Would run: go build, go vet, go test -short, plugin check-ports"
else
    echo "  Running go build..."
    (cd "$GO_DIR" && go build ./...) || fail "go build failed"
    ok "go build"

    echo "  Running go vet..."
    (cd "$GO_DIR" && go vet ./...) || fail "go vet failed"
    ok "go vet"

    # Broad test gate: the same command as ci.yml.
    echo "  Running go test -short..."
    (cd "$GO_DIR" && go test -short ./...) || fail "go test -short failed"
    ok "go test -short"

    # Plugin port drift gate: regenerate every target tree into a tempdir and
    # diff against the committed trees. Shipping stale generated ports would
    # push out-of-sync Codex/Claude plugins. Run via 'go run' so this
    # works before the CLI binary is rebuilt later in the pipeline.
    echo "  Running plugin check-ports..."
    (cd "$GO_DIR" && go run ./cmd/wipnote plugin check-ports) \
        || fail "plugin ports out of sync — run 'wipnote plugin build-ports' and commit the regenerated trees"
    ok "plugin check-ports"
fi

if $BUILD_ONLY; then
    echo -e "\n${GREEN}Build-only complete. All quality gates passed.${NC}"
    exit 0
fi

# ── Changelog ──────────────────────────────────────────────────

# Runs before the version bump, and also when a retry finds the version bumped.
if [[ -n "$VERSION" ]] && ! $DOCS_ONLY; then
    step "Dating the changelog"

    if grep -q "^## \[${VERSION//./\\.}\]" "$CHANGELOG"; then
        ok "CHANGELOG.md already has $VERSION"
    else
        # What was unreleased is now this version, under a new empty heading.
        TODAY="$(date +%Y-%m-%d)"
        DATED="$(mktemp)"
        awk -v heading="## [$VERSION] - $TODAY" \
            '{ print } !done && $0 == "## [Unreleased]" { print "\n" heading; done = 1 } END { exit !done }' \
            "$CHANGELOG" > "$DATED" || fail "CHANGELOG.md has no '## [Unreleased]' line to release"
        if $DRY_RUN; then
            ok "[dry-run] Would move the unreleased entries under $VERSION"
        else
            cat "$DATED" > "$CHANGELOG"
            ok "CHANGELOG.md: the unreleased entries are now $VERSION"
        fi
        rm -f "$DATED"
    fi
fi

# ── Cloud installer pin ────────────────────────────────────────

# Like the changelog, this also runs when a retry finds the version bumped.
if [[ -n "$VERSION" ]] && ! $DOCS_ONLY; then
    step "Moving the cloud installer's pin"

    PINNED="$(mktemp)"
    awk -v pin="WIPNOTE_PIN=\"$VERSION\"" \
        '/^WIPNOTE_PIN="/ { print pin; done = 1; next } { print } END { exit !done }' \
        "$CLOUD_SETUP" > "$PINNED" || fail "$CLOUD_SETUP has no WIPNOTE_PIN line to move"
    if $DRY_RUN; then
        ok "[dry-run] Would move the cloud installer's pin to $VERSION"
    else
        cat "$PINNED" > "$CLOUD_SETUP"
        ok "cloud-env-setup.sh installs $VERSION"
    fi
    rm -f "$PINNED"
fi

# ── Version bump ───────────────────────────────────────────────

if [[ -n "$VERSION" && "$VERSION" != "$CURRENT_VERSION" ]]; then
    step "Bumping version: $CURRENT_VERSION → $VERSION"

    if $DRY_RUN; then
        ok "[dry-run] Would update $PLUGIN_JSON and $MANIFEST_JSON"
    else
        if [[ "$OSTYPE" == "darwin"* ]]; then
            sed -i '' "s/\"version\": \"$CURRENT_VERSION\"/\"version\": \"$VERSION\"/" "$PLUGIN_JSON"
            sed -i '' "s/\"version\": \"$CURRENT_VERSION\"/\"version\": \"$VERSION\"/" "$MANIFEST_JSON"
            sed -i '' "s/\"version\": \"[0-9][0-9.]*\"/\"version\": \"$VERSION\"/" "$MARKETPLACE_JSON"
        else
            sed -i "s/\"version\": \"$CURRENT_VERSION\"/\"version\": \"$VERSION\"/" "$PLUGIN_JSON"
            sed -i "s/\"version\": \"$CURRENT_VERSION\"/\"version\": \"$VERSION\"/" "$MANIFEST_JSON"
            sed -i "s/\"version\": \"[0-9][0-9.]*\"/\"version\": \"$VERSION\"/" "$MARKETPLACE_JSON"
        fi
        ok "Updated plugin.json + manifest.json + marketplace.json"
    fi
fi

# ── Regenerate port trees ─────────────────────────────────────

if [[ -n "$VERSION" && "$VERSION" != "$CURRENT_VERSION" ]]; then
    step "Regenerating codex/antigravity port trees"

    if $DRY_RUN; then
        ok "[dry-run] Would run: wipnote plugin build-ports"
    else
        echo "  Running wipnote plugin build-ports..."
        (cd "$PROJECT_ROOT" && go run ./cmd/wipnote plugin build-ports) \
            || fail "plugin build-ports failed"
        ok "Regenerated codex-marketplace and antigravity-extension trees"
    fi
fi

# ── Commit + push ──────────────────────────────────────────────

step "Git commit and push"

if $DRY_RUN; then
    if $DOCS_ONLY; then
        ok "[dry-run] Would commit the staged docs, README.md and CHANGELOG.md and push to origin/main"
    else
        ok "[dry-run] Would commit version bump and push to origin/main"
    fi
    if ! $DOCS_ONLY && [[ -n "$VERSION" ]]; then
        ok "[dry-run] Would tag v$VERSION"
    fi
else
    # Commit only this run's own files: the version files, changelog, cloud
    # installer and port trees, or for --docs-only the docs already staged.
    # Anything else that is staged, also by another process during this run,
    # stays staged.
    if $DOCS_ONLY; then
        docs_commit || fail "docs commit failed; nothing was pushed"
    else
        release_commit "release: v$VERSION" \
            "$PLUGIN_JSON" "$MANIFEST_JSON" "$MARKETPLACE_JSON" "$CHANGELOG" "$CLOUD_SETUP" \
            port/packages/codex-marketplace port/packages/antigravity-extension \
            || fail "release commit failed; nothing was tagged or pushed"
    fi
    if $RELEASE_COMMITTED; then
        ok "Committed"
    else
        ok "No changes to commit"
    fi

    if ! $DOCS_ONLY && [[ -n "$VERSION" ]]; then
        git tag "v$VERSION" "$RELEASE_SHA"
        ok "Tagged v$VERSION"
    fi

    # Local refs can move after validation. Publish main and the release tag
    # atomically from the checked SHA and exclude unrelated tags on both paths.
    if ! $DOCS_ONLY && [[ -n "$VERSION" ]]; then
        git push --atomic --no-follow-tags origin "$RELEASE_SHA:refs/heads/main" "$RELEASE_SHA:refs/tags/v$VERSION"
    else
        git push --no-follow-tags origin "$RELEASE_SHA:refs/heads/main"
    fi
    ok "Pushed to origin/main"
fi

if $DOCS_ONLY; then
    echo -e "\n${GREEN}Docs-only push complete.${NC}"
    exit 0
fi

# ── GitHub Release ─────────────────────────────────────────────

step "GitHub Release"

if $DRY_RUN; then
    ok "[dry-run] GitHub Actions will auto-create release from v$VERSION tag"
else
    echo "  GitHub Actions (release-go.yml) will automatically:"
    echo "    1. Build cross-platform binaries via GoReleaser"
    echo "    2. Create GitHub Release with assets"
    echo ""
    echo "  Monitor: gh run list --workflow=release-go.yml --limit 3"
    ok "Tag v$VERSION pushed — release pipeline triggered"
fi

# ── Update local install ──────────────────────────────────────

step "Update local install"

if $DRY_RUN; then
    ok "[dry-run] Would rebuild CLI binary + mirror bundled plugin trees via 'wipnote build'"
else
    # Phase B of the marketplace-to-bundled-plugin migration: `wipnote claude`,
    # `wipnote codex`, and `wipnote antigravity` now resolve the bundled harness
    # trees laid down by `wipnote build` (locally) or `brew install wipnote` /
    # the release tarball (production). There is no longer a separate
    # marketplace clone to pull or a marketplace plugin to uninstall/install.
    #
    # `wipnote build` does both: it compiles the new binary into ~/.local/bin
    # AND mirrors plugin/, port/packages/codex-marketplace/, and
    # port/packages/antigravity-extension/ into ~/.local/share/wipnote/. The launchers
    # pick those up automatically on next invocation.
    #
    # Bootstrap from source via `go run` so we don't depend on a pre-existing
    # wipnote binary in PATH (chicken-and-egg).
    (cd "$PROJECT_ROOT" && go run ./cmd/wipnote build 2>&1 | tail -1)
    ok "CLI binary + bundled plugin trees refreshed"
fi

# ── Post-release ───────────────────────────────────────────────

step "Post-release"

echo "  To check CI status:      gh run list --workflow=release-go.yml --limit 3"
echo "  To verify release:       gh release view v$VERSION"

echo -e "\n${GREEN}Deploy complete: v$VERSION${NC}"
