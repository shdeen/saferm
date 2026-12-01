# Configuration

SafeRM reads its settings from `~/.saferm/config.toml`. The CLI, the desktop app, and SafeRM Notify use the same file. Changes take effect without restarting any of them.

## Settings

| Key | Type | What it does |
| --- | --- | --- |
| `trash-path` | String | The trash directory: the folder that deleted items go to. SafeRM creates it on the first delete. Changing the setting doesn't move existing trash; see [Move the trash directory](recovery.md#move-the-trash-directory). |
| `retain-period` | Whole number, 0 or more | Days that a resolved action stays in history before cleanup can remove its record. With 0, resolved records are removable at once. It never erases items from trash; see [Cleanup eligibility](cli.md#cleanup-eligibility). |
| `list-limit` | Whole number, 0 or more | The most actions that `saferm list` shows as text. With 0, it shows every action. `--limit` overrides it for one run. It doesn't apply to `--json` output or to the desktop app. |
| `cli-no-notify` | `true` or `false` | With `true`, a pending request made through the `saferm` command produces no desktop notification. The request is still recorded and still waits for your decision. Requests made in the desktop app are not affected. |
| `require-review` | Array of strings | Review rules for sensitive items. A delete or move that affects an item they protect waits for your approval; see [Review rules](review-rules.md). |

`trash-path` may start with `~`. A relative path is resolved against the working directory of whichever program runs the operation, so use an absolute or `~` path.

Without a configuration file, SafeRM uses its built-in values: trash goes to `~/.saferm/trash`, the retention period is 30 days, a text list shows 20 actions, requests made through the `saferm` command produce notifications, and the list of review rules is empty. `saferm config --default` prints those values:

```toml
trash-path = "~/.saferm/trash"
retain-period = 30
list-limit = 20
cli-no-notify = false
require-review = []
```

## View and edit the settings

```sh
saferm config            # Shows all settings in effect, and where they come from
saferm config --setup    # Create the config file at `~/.saferm/config.toml` using program defaults
```

`--setup` leaves an existing file unchanged. Edit the file in a text editor, or use **Settings** in the desktop app. The app saves each change automatically and rewrites the whole file in its own layout, which drops comments and custom formatting. The rewritten file holds the values in effect, so a value SafeRM couldn't use is replaced by the built-in one. The app accepts only an existing folder as the trash path, and it doesn't save a malformed review rule.

To replace the file with the built-in values, run `saferm config --setup --reset`, or use **Reset to defaults** in the app. Both ask first when a file exists. In the CLI, an empty answer means yes.

## Missing and unusable values

SafeRM always has a trash directory, a retention period, a list limit, and a notification preference. It uses the built-in value in these cases:

- `trash-path`: the file leaves it out or sets it blank, or sets something SafeRM can't use as a folder: a value that isn't a string, a file, a path through a file, or a path that can't be resolved, such as one through a loop of symbolic links. A folder that doesn't exist yet can be used; SafeRM creates it on the first delete.
- `retain-period`: the file leaves it out, or sets anything other than a whole number of 0 or more.
- `list-limit`: the file leaves it out, or sets anything other than a whole number of 0 or more.
- `cli-no-notify`: the file leaves it out, or sets anything other than `true` or `false`.

When the file sets a value that SafeRM can't use, `saferm config` shows an error for that setting that names the value from the file. The desktop app's **Settings** page shows the same error. A missing or blank value shows no error.

When the file leaves out `require-review`, there are no review rules and nothing needs approval. An empty array has the same effect.

SafeRM ignores keys it doesn't recognize, including misspelled ones. A malformed review rule doesn't stop a request from being recorded: every delete and move is recorded as pending, and its command reports the rule as an error and exits with status 1; see [Empty and malformed rules](review-rules.md#empty-and-malformed-rules). When the file isn't valid TOML, or its `require-review` isn't an array of strings, SafeRM stops every command except `saferm help`, `saferm config --default`, and `saferm config --setup`.

## Files in ~/.saferm

SafeRM creates these files and folders readable only by you.

| Path | Contents |
| --- | --- |
| `config.toml` | Settings. |
| `saferm.sqlite` | Action history. |
| `trash/` | Deleted items, unless `trash-path` names another folder. |
| `notifications.log` | Errors from the desktop app and SafeRM Notify. |

Uninstalling SafeRM leaves this folder in place.

Revised 2026-11-29
