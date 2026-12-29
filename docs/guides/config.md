# Settings files: read, version and change them

`wipnote config` works on the settings files of Claude Code, of the user and of
the current project: settings, MCP servers, instructions, rules, skills, agents
and commands. Hook scripts are listed only.

## Before the first save

**Read `wipnote config show <path>` for each text file before the first
`wipnote config save`.** A saved version keeps what `show` prints.

- In a JSON file a value is shown only when its key is on a list of safe keys.
  Every other value is replaced by its type and count. The arguments of a
  permission rule are shown only when they are a few plain words, as in
  `git log *`.
- In a text file wipnote looks for credentials, variables that a shell command
  sets, private paths and your user name. A file with one of them is not
  stored. **This check is best effort.** A secret that looks like an ordinary
  word can pass, and so can a user name that is also a common word.

## Commands

| Task | Command |
|---|---|
| See the files and who usually writes them | `wipnote config list` |
| See one file | `wipnote config show <path>` |
| Find the rule that denies a tool | `wipnote config why <tool>` |
| Save a version | `wipnote config save` |
| See and compare versions | `wipnote config log [path]`, `wipnote config diff <version>` |
| Go back to a version | `wipnote config rollback <version> <path>` |
| Change one key | `wipnote config set <file> <key> <json>` |
| Take one change back | `wipnote config undo <backup>` |

Add `--dry-run` to a change or a rollback to see it first.

## What to expect

- Versions are in `~/.wipnote/config-history`. wipnote writes their messages.
- Each change first copies the whole file, secrets included, to
  `~/.wipnote/config-backups`, which only you can read. Nothing deletes these
  copies.
- A rollback of a JSON file keeps the hidden values of the live file. It refuses,
  and names the key, when one of them would be lost.
- A rollback of a text file writes exactly the saved text or nothing. It refuses,
  and names the lines, when a part was not saved or when the live file has a
  part that is never saved. Such parts are the query, the fragment and the login
  of a URL, and the full path of your home folder. Write `~` in place of that
  path.
- An undo of a deletion also restores the permissions of the file.
- An undo refuses when the file changed since.
- Changing an existing file works on Linux and macOS only.
