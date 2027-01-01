# Chrome Web Store listing: wipnote cloud setup

The text to enter in the Chrome Web Store dashboard. The extension is not in
the store yet.

## Single purpose

Fill in the "Add cloud environment" form at claude.ai with settings that the
person copied from wipnote, when they click the toolbar icon.

## Short description

The same text as `description` in `internal/cloudenv/extension/manifest.json`:

> Click the icon to fill in the Claude Code cloud environment form with settings copied from wipnote. You review and save.

## Long description

> wipnote cloud setup fills in the form that creates a Claude Code cloud environment, so that you do not copy each setting by hand.
>
> How to use it:
> 1. Copy the environment settings of your project in wipnote.
> 2. At claude.ai, open Settings > Code > Cloud environments > Add.
> 3. Click the wipnote icon in the toolbar.
> 4. Read what was filled in, add your repository and save.
>
> A note on the page lists each field that was filled in and each one that needs you. The extension never presses Save and never replaces text that you wrote. On other sites, a click only opens claude.ai in a new tab.
>
> If Chrome or the page does not let the extension read the clipboard, it asks you to paste the settings instead.
>
> The extension stores nothing and sends nothing.
>
> Anthropic did not make this extension and is not affiliated with it. Claude and Claude Code are names of Anthropic's products.

## Permissions

| Permission | Reason |
|---|---|
| `activeTab` | Gives access to the current tab only after you click the icon, to check that it is claude.ai and to fill in the open form. |
| `scripting` | Runs the packaged script `fill.js` in that tab, which fills in the form. |

There are no host permissions and no remote code: every script is in the
package.

## Data use answers

The store counts reading data on the device as handling it, so check the
current wording of each question before you answer it.

| Question | Answer |
|---|---|
| Does the extension collect or send user data? | No. It reads the clipboard and the open form after a click, on this computer only. |
| Data types collected (personal, health, financial, authentication, communications, location, web history, user activity, website content) | None is collected. |
| Sold or transferred to third parties | No. |
| Used or transferred for purposes unrelated to the single purpose | No. |
| Used to determine creditworthiness or for lending | No. |
| Remote code | No. |
| Privacy policy | The public address of [privacy.md](privacy.md). |

## Versions

The manifest holds the version. Each upload to the store needs a higher one.

| Version | Changes |
|---|---|
| 0.0.1 | First version: fills in the environment form on a click. Not uploaded. |

## Build the upload

```bash
scripts/package-extension.sh <output folder>
```
