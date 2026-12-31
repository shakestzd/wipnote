# wipnote-questions (mod)

A Claude Code mod that lists the open wipnote questions across work items in a pane and answers them. The CLI owns the data. The mod keeps the last list.

## What it does

- `/questions-pane` opens the pane. It runs `wipnote question list --open --format json-store` and checks for changes every five seconds while open. Each row shows the question, item, age, `blocking` and the recommended key (★), then its options.
- `/answer-question <question-id> <option-key>` runs `wipnote question answer <qid> <key>`. Use `/answer-question <question-id> --text <reply>` for questions marked "free text".
- The toast shows any overturn or reopen warning. Otherwise it shows the first output line. The pane shows the full output and removes the answered row.
- The orchestra band shows open and blocking counts. It announces new blocking questions. Work item cards list each item's open questions.

Click an option to answer. To answer the top question by keyboard, focus the pane with Ctrl+X Tab or a click. Press the option digit (1–4). The pane ignores a second press while recording the answer.

## Refresh timing

Use the CLI and both mods from the same release. If the CLI rejects `json-store`, update wipnote.

The first read locates the store. The next check reads again to catch saves during that first read.
After that, the mods check folder timestamps and refresh the list when they change.

The following changes may take up to five minutes to appear.

- The store moves during a session and the old folder remains.
- An item uses `<id>/index.html`.
- Someone edits an item in place.

## Files

```
.claude-plugin/plugin.json   manifest
hooks/hooks.json             { "modules": ["./register.tsx"] }
hooks/register.tsx           commands, 5 s poll, Pane render
hooks/model.ts               pure helpers: argv, list JSON, row and count lines
types/index.d.ts             row and listing types, plugin state
tests/model.test.ts          claude plugin test suite
tests/pane.test.tsx          pane: option buttons answer the question
```

## Tests

```
claude plugin test mods/wipnote-questions
```
