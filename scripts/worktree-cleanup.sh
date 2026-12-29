#!/usr/bin/env bash
set -euo pipefail

# Usage: ./scripts/worktree-cleanup.sh [--base-dir DIR] [--force]
# Removes all worktrees and optionally deletes branches

BASE_DIR="worktrees"
FORCE=false

# Parse arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --base-dir)
            BASE_DIR="$2"
            shift 2
            ;;
        --force)
            FORCE=true
            shift
            ;;
        *)
            echo "Unknown option: $1"
            echo "Usage: $0 [--base-dir DIR] [--force]"
            exit 1
            ;;
    esac
done

# delete_branch BRANCH: save the tip under a ref that git gc respects, then delete
# the branch while it is still at that tip and no worktree has it checked out.
delete_branch() {
    local branch="$1" ref="refs/heads/$1" tip worktrees
    tip=$(git rev-parse --verify --quiet "$ref") || return 0
    if ! git update-ref --no-deref "refs/wipnote-archive/${branch}/${tip}" "$tip"; then
        echo "  Keeping branch ${branch}: its tip ${tip} could not be saved"
    elif ! worktrees=$(git worktree list --porcelain); then
        echo "  Keeping branch ${branch}: git could not list the worktrees"
    elif [[ $'\n'"${worktrees}"$'\n' == *$'\n'"branch ${ref}"$'\n'* ]]; then
        echo "  Keeping branch ${branch}: a worktree has it checked out"
    elif ! git update-ref --no-deref -d "$ref" "$tip"; then
        echo "  Keeping branch ${branch}: it moved past ${tip} or git would not delete it"
    else
        git config --local --remove-section "branch.${branch}" 2>/dev/null || true
    fi
}

echo "Cleaning up worktrees in ${BASE_DIR}/..."

if [ ! -d "$BASE_DIR" ]; then
    echo "No worktrees directory found."
    exit 0
fi

# Track if we removed anything
REMOVED=0

for wt in "$BASE_DIR"/*/; do
    [ -d "$wt" ] || continue
    name=$(basename "$wt")
    branch="feature/${name}"

    # Check if branch is merged
    if git merge-base --is-ancestor "refs/heads/$branch" main 2>/dev/null; then
        echo "  Removing (merged): $name"
        git worktree remove "$wt" 2>/dev/null || true
        delete_branch "$branch"
        REMOVED=$((REMOVED + 1))
    elif [ "$FORCE" = true ]; then
        echo "  Force removing (unmerged): $name"
        git worktree remove --force "$wt" 2>/dev/null || true
        delete_branch "$branch"
        REMOVED=$((REMOVED + 1))
    else
        echo "  Skipping (unmerged): $name — use --force to remove"
    fi
done

# Prune stale worktree references
git worktree prune

echo ""
if [ "$REMOVED" -gt 0 ]; then
    echo "Remaining worktrees:"
    if git worktree list | grep -q "$BASE_DIR"; then
        git worktree list | grep "$BASE_DIR" || true
    else
        echo "  None"
    fi
else
    echo "No worktrees were removed."
fi

# Remove empty base dir
if [ -d "$BASE_DIR" ] && [ -z "$(ls -A "$BASE_DIR" 2>/dev/null)" ]; then
    rmdir "$BASE_DIR" 2>/dev/null && echo "✅ Removed empty ${BASE_DIR}/" || true
fi
