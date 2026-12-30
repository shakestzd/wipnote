# Settings files: list, show and explain them

`wipnote config` reads the settings files of Claude Code, of the user and of the
current project: settings, MCP servers, instructions, rules, skills, agents and
commands. Hook scripts are listed only. It changes nothing and
records no session.

| Task | Command |
|---|---|
| See the files and who usually writes them | `wipnote config list` |
| See one file | `wipnote config show <path>` |
| Find the rules that name a tool | `wipnote config why <tool>` |

Add `--json` for output that a program can read.

## Which files

- The user's files are in `~/.claude`, and in `~/.claude.json`. When
  `CLAUDE_CONFIG_DIR` is set, both are in the folder that it names.
- A file that your `CLAUDE.md` names with `@path` is not listed, and `show` does not
  take it. Open it yourself.
- The project is the root of the git checkout that holds your current folder, or the
  folder that `--project-dir` names. A submodule is a checkout of its own. `why` also
  looks in the folder itself. Outside git the project is that folder:
  a wipnote store in a folder above it, or `WIPNOTE_PROJECT_DIR`, does not count.
- `list` and `show` follow no link below these folders. `list` names such a link
  with an error, and `show` refuses it. The folders themselves can be links: you
  chose them.
- `show` takes a full path or one from the root of the checkout. When git fails, that
  root is not known, and `show` takes only a full path.
- The writer in `list` is the usual writer of the file, not a proof of who wrote
  a value.
- `tracked=true` means that a git repository holds the file.

## What show hides

- In a JSON file a value is shown only when its key is on a list of safe keys.
  Every other value is replaced by its type and count. The arguments of a
  permission rule are shown only when they are a few plain words, as in
  `git log *`.
- In a text file wipnote looks for credentials, variables set with `env` or a
  shell builtin such as `export`, private paths and your user name. A file with
  one of them is not shown, and the message names the line. A variable set in
  front of a command, as in `NAME=value make`, is found only when its name or
  value looks like a credential. Text after another variable is not found, as in
  `export URL=$HOST/name`.
- JSON inside a text file, such as an example in `CLAUDE.md`, is checked as text
  only. The value of an unknown key is not hidden there.
- **The paths and names of the files are printed as they are**, by `list`, by
  `why` and in messages. They can hold your user name or another private name.

**The check of text files is best effort.** A secret that looks like an ordinary
word can pass, and so can a user name that is also a common word. Look at the
output of `wipnote config show` before you pass it on.

## What why reads

`why` opens only settings files that Claude Code can read:

1. the user's `settings.json`
2. `.claude/settings.json` of the current folder and of the checkout's root
3. `.claude/settings.local.json` of the main checkout's root, of the checkout's
   root and of the current folder. In a linked worktree Claude Code uses the file
   of the main checkout. An older version could leave one in the folder where it
   started. Claude Code uses the file of the starting folder alone on Windows, when
   the repository is your home folder, and when its root, `.git` or `.claude`
   belongs to another user. `why` does not check that, and lists each file.
4. the same files for the folder that Claude Code was started in
   (`CLAUDE_PROJECT_DIR`), unless you name a project with `--project-dir`. That
   folder then takes the place of the current one.
5. the managed settings of this machine, which an administrator sets:
   `managed-settings.json`, then the `.json` files in `managed-settings.d`

**A project file counts only for the sessions that read it.** Claude Code reads
the shared `.claude/settings.json` in the folder where the session started, not
from the root above it. `why` does not know that folder, so it lists the rules of
each place and names the file.

Claude Code follows links to these files, so `why` does too. `show` does not, so
`why` can name a rule in a file that `show` refuses.

## What why says

`why` names the file, the list and the position of each rule for the tool, and
gives the rule in the form that `show` uses. Then it says what this rule alone does
(`effect` in the JSON):

| Text | Meaning |
|---|---|
| `denies every use` | A deny rule without arguments, `Bash(*)`, `PowerShell(*)` or `WebFetch(domain:*)`. |
| `denies some uses` | Another deny rule with arguments. `why` does not work out what it denies. |
| `exempts paths` | A `Read` or `Edit` rule such as `Read(!sample.env)`. It takes paths out of earlier rules and denies nothing. |
| `asks`, `allows` | A rule of the ask or the allow list. |

**`why` gives no verdict for a session**, because it cannot know where one starts. A
shared project file has the note `counts for sessions started in its folder`. When no
file has a deny rule for the tool, `why` says `No deny rule found in the files checked`
and lists them.

`No deny rule found` does not mean that you can use the tool: a rule from a
command line, such as `--disallowedTools`, or from a server is in none of these
files. To take a rule back, remove it at its position. In a managed file only an
administrator can do that.

`why` leaves out a rule that Claude Code skips by its
[permissions page](https://code.claude.com/docs/en/permissions):

- an allow rule with a `*` in the tool name, unless a literal server comes first,
  as in `mcp__github__get_*`
- a label with spaces in place of a tool name, such as `Stop Task`
- an MCP rule with arguments in the allow list, for more than one tool, or without
  a parameter
- a rule for the main field of a tool, such as `Bash(command:rm *)`
- a path in a rule for `Write`, `NotebookEdit`, `Glob` or `Grep`, which count only
  as `Edit` or `Read` rules

**A rule can cover a tool that it does not name.** `Edit(docs/**)` also stops `Write`,
and a deny rule `Read(docs/**)` also stops `Grep`, `Edit` and `Write`. `why` lists a rule only for the tool that it
names (`Task` is the old name of `Agent`), and then says which other tools to ask for (`alsoCheck` in the JSON).

A malformed value or rule, such as `Read(` or `Bash[`, stops `why` with an error that names the
file and the list, because a rule can be lost in it. For a malformed rule it names
the position too. A folder `managed-settings.d` that cannot be read stops it as
well, and so does a git that fails, because the rules of the main checkout are then
unknown.
