# Sourced by deploy-all.sh. It is a separate file so a test can run the step
# without a release. It must stay bash 3.2 compatible (macOS).

# release_commit MESSAGE PATH...
#
# Commits the changes under the PATHs and nothing else. Other processes can
# stage files while a release runs, so the commit names its paths and leaves
# the rest of the index staged. PATHs are names, never wildcards. Sets
# RELEASE_COMMITTED to true or false and, on success, RELEASE_SHA to the commit
# to publish: the checked commit, or HEAD when there was nothing to commit.
# Returns non-zero, naming the files, if the new commit touches anything else
# (a commit hook can add files). It then undoes the commit, so a rerun cannot
# find "nothing to commit" and publish it.
release_commit() {
    local message="$1" before new path stray
    shift
    RELEASE_COMMITTED=false
    RELEASE_SHA=""
    # Without :(literal) git reads a name such as docs/[id].md as a wildcard.
    # Not --literal-pathspecs, which commit hooks would inherit.
    local paths=()

    for path in "$@"; do
        paths+=(":(literal)$path")
        # A staged deletion matches no file, and git add rejects such a path.
        if [[ -e "$path" || -L "$path" ]]; then
            git add -- ":(literal)$path" || return 1
        fi
    done
    if git diff --cached --quiet --ignore-submodules=none -- "${paths[@]}"; then
        RELEASE_SHA="$(git rev-parse HEAD)" || return 1
        return 0
    fi

    before="$(git rev-parse HEAD)" || return 1
    git commit -m "$message" -- "${paths[@]}" || return 1
    new="$(git rev-parse HEAD)" || return 1

    local others=(':/')
    for path in "$@"; do
        others+=(":(exclude,literal)$path")
    done
    if ! stray="$(git -c core.quotepath=off diff --name-only --no-renames --ignore-submodules=none "$before" "$new" -- "${others[@]}")"; then
        echo "Could not check which files the new commit touches." >&2
        _release_undo "$before" "$new"
        return 1
    fi
    if [[ -n "$stray" ]]; then
        {
            echo "The new commit touches files outside the release paths:"
            echo "$stray"
        } >&2
        _release_undo "$before" "$new"
        return 1
    fi
    RELEASE_COMMITTED=true
    RELEASE_SHA="$new"
}

# _release_undo BEFORE NEW moves HEAD from NEW back to BEFORE and leaves the
# index and the files alone. It does so only when NEW is one commit on top of
# BEFORE and HEAD is still NEW, so it never drops another process's commit.
_release_undo() {
    local before="$1" new="$2"
    if [[ "$(git rev-parse "$new^")" == "$before" ]] \
        && git update-ref -m "release: undo refused commit" HEAD "$before" "$new"; then
        echo "The commit was undone. Its changes are still in the index and files." >&2
        return 0
    fi
    {
        echo "HEAD moved during the release, so the commit was NOT undone."
        echo "Do not run the release again until you have removed it:"
        echo "  git log --oneline $before..HEAD    (find the release commit)"
        echo "  git rebase --onto <commit>^ <commit> --autostash"
    } >&2
}

# docs_commit commits the files that are already staged under docs/, README.md
# and CHANGELOG.md, and names every other staged file, which stays staged.
docs_commit() {
    local file left
    local docs=()
    RELEASE_COMMITTED=false
    RELEASE_SHA=""

    # A final empty record marks a successful diff. Earlier EOF means failure.
    while true; do
        IFS= read -r -d '' file || return 1
        [[ -n "$file" ]] || break
        docs+=("$file")
    done < <(git diff --cached --name-only --no-renames -z -- docs README.md CHANGELOG.md && printf '\0')

    # With no paths, git would take the whole index.
    if [[ ${#docs[@]} -gt 0 ]]; then
        release_commit "docs: update documentation" "${docs[@]}" || return 1
    else
        RELEASE_SHA="$(git rev-parse HEAD)" || return 1
    fi

    left="$(git -c core.quotepath=off diff --cached --name-only --no-renames --ignore-submodules=none)" || return 1
    if [[ -n "$left" ]]; then
        echo "Staged and not committed:"
        echo "$left"
    fi
}
