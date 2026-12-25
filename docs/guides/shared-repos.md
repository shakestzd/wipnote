# Shared repositories

Use wipnote in a repository whose other contributors do not use it. They see no wipnote folder, no work item ids and no extra commits.

## Where the store is

`wipnote init` puts the store in `~/.wipnote/projects/`, outside the repository. The store is its own local git repository with no remote. It stays on your machine, so two people who both use wipnote do not see each other's items.

## What git shows

With a store outside the repository, wipnote keeps work item ids out of git:

- A branch is named after the item's title, such as `feature/add-login-page`.
- Commit messages, pull requests and code carry no id. A hook blocks an agent's command that would add one, and a push of commits that hold one.
- Agents are told these rules when a session starts.

The hook reads the commands an agent runs. It does not check what you type in your own terminal, and it cannot see inside a script. The check at push reads the commits themselves, so it catches most of what an earlier check could not see. A very large push can outlast the check, and then it goes through.

## How commits stay linked

Git says what the work is, and the store points to it. wipnote records each branch and its item in `git-branches.json` in the store. It reads the commits from the branch.

| Event | What wipnote does |
|---|---|
| An agent commits | Links the commit to the item |
| An agent pulls, fetches, merges or rebases | Reads the branches again |
| A squash or rebase merge lands | Links the commit on the default branch, and drops the replaced ones once their branch is gone |
| You complete the item | Links every commit on its branch |

Run `wipnote link commits` after you commit or merge outside an agent session. Run `wipnote lineage <sha>` to see the item behind a commit.

A squash merge is matched by its change. wipnote compares the last 500 commits that touch the same files. If the merge also changed other lines, such as a conflict fix, it cannot match it. Link that commit with `wipnote feature link-commit <id> <sha>`.

Do the same for commits you made outside an agent session and then fast-forwarded into the default branch. Git no longer shows which branch they came from.

## Change the default

Set `git.itemIds` in `~/.wipnote/config.json` for every project, or in the store's `.wipnote/config.json` for one:

```json
{"git": {"itemIds": true}}
```

`true` allows ids in branch names and commits. `false` keeps them out, also for a store inside the repository. Without the setting, ids stay out only when the store is outside the repository.

A branch that already has an id in its name keeps it. Push it under a plain name with `git push <remote> HEAD:<plain-name>`.
