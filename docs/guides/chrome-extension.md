# Test the Chrome extension

The extension "wipnote cloud setup" fills in the "Add cloud environment" form
at claude.ai. It is not in the Chrome Web Store yet, so load the folder
unpacked. There is no build step.

## Load it

1. Open `chrome://extensions`.
2. Turn on **Developer mode** (top right).
3. Press **Load unpacked** and choose `internal/cloudenv/extension` in your
   copy of the repository.
4. Open the puzzle-piece menu in the toolbar and pin **wipnote cloud setup**.

## Try it

1. Copy these test settings:

   ```json
   {"wipnoteCloudEnvironment":1,"name":"test","network":"limited","hosts":"example.com","variables":"A=1","script":"echo ok","repository":"owner/name"}
   ```

2. At claude.ai, open **Settings > Code > Cloud environments > Add**.
3. Click the wipnote icon. Chrome may ask to let claude.ai read the clipboard.
4. Check the note on the page against the form. Do not save a test environment.

| Where you click | What happens |
|---|---|
| claude.ai with the form open | the form is filled in, and a note lists each field |
| claude.ai without the form | a note says how to open it |
| any other tab | claude.ai/code opens in a new tab |
| the script cannot be injected | the icon shows `!`, and its tooltip gives the reason |

After you change a file, press the reload button on the extension's card.

## Package it

`scripts/package-extension.sh <output folder>` writes
`wipnote-extension-<version>.zip`. The listing text is in
[store.md](../extension/store.md).
