# Changelog

## [Unreleased]

## [0.2.1] 2026-12-06

### Changed

- Ask at the desktop app's first launch on Windows whether to start SafeRM Notify now and whenever you sign in, in place of setting it to start without asking. **Yes** starts SafeRM Notify and sets it to start at sign-in. **No** leaves it off, and the app doesn't ask again. The app doesn't ask when SafeRM Notify is already set to start at sign-in.
- Offer Microsoft Edge WebView2 when the desktop app opens on Windows without it, in place of installing WebView2 during setup. **OK** downloads Microsoft's WebView2 installer through your browser.
- Print the program's name before the version in the text output of `saferm version`, `--version`, and `-v`. The `--json` output still holds the version alone.
- Sign the Windows uninstaller, and the plug-in libraries that setup loads while it runs.
- Show SafeRM's publisher in the Windows **Installed apps** list.

### Fixed

- Stop the Windows uninstall when a SafeRM program is in use, with a message that names the program. The uninstall used to remove SafeRM from **Installed apps** and leave the program in place.
- Remove the entries that SafeRM Notify creates for Windows notifications when you uninstall SafeRM.
- Return from the Windows install script, `install.ps1`, as soon as setup exits. When setup restarted SafeRM Notify, the script waited until SafeRM Notify exited.
- Finish the Windows install script without an error when Windows briefly prevents removing the downloaded setup file after setup exits.

## [0.2.0] - 2026-11-28

### Added

- Add `saferm version`, `--version`, and `-v`, which print the installed version.
- Add `--limit <count>` to `saferm list` to allow limiting results, showing 20 by default.
- Add to list footer a count of returned items out of total recorded actions.
- Add the `list-limit` setting, which sets how many actions the text list shows by default, and the `cli-no-notify` setting, which keeps pending actions recorded by the CLI from being sent to SafeRM Notify.
- Record the item that each request is for (its file identity, type, modification time, and size), and apply a replacement answer or an approval only to that unchanged item. When another item or a changed item is at the path, SafeRM changes nothing and reports `not the same item, or the item has changed since the request`.
- Add **Choose file** and **Choose folder** to each path field of the desktop app's forms.
- Add the **CLI text list limit** and **Don’t send notification for CLI actions** settings to the desktop app's Settings page.
- Show the app's version on the desktop app's Help page, and add **Learn More**, which opens the SafeRM documentation, there and in the macOS **Help** menu.
- Show the name of each icon button of the desktop app in a tooltip when you point at it or move keyboard focus to it. The collapsed sidebar shows the names of its controls the same way.
- Shorten a path that is too long for its row of the desktop app's list to its last folders and its name, as in `…/drafts/brief.txt`. Pointing at the path, or moving keyboard focus to it, shows the whole path. The two paths of a move keep the folder, drive, or share that tells them apart.
- Open the desktop app from a notification's **Approve** or **Deny** when the decision needs an answer or fails. The app asks its question once, or shows the error with the actions that were recorded, and never repeats a failed decision.

### Changed

- Ask before `saferm move` or `saferm restore` replaces an existing item, with no option needed. `-f`/`--force` skips the question, and the replaced item still goes to recoverable trash.
- Move a file into the destination when the destination is an existing directory.
- Show each action of the text list on one line, with its ID, a short request time, type, status, requester, reason, and path. A move shows its source and its destination, and a long path or reason is shortened.
- List pending actions first in the text list, then the most recent other actions, oldest first, so the newest action is on the last line. `--json` output keeps its own order.
- Return the newest actions first from `saferm list --json` when a `--limit` above 0 is given. Without one, it still returns every action, oldest first.
- Exit with status 1 whenever the command did not finish: a request saved as pending, a declined or unanswered question, a blocked restore, a partial purge, or a failure. The result on standard output still names the pending action.
- Show paths in error messages as they are, with single backslashes on Windows, and name each path once.
- Report an unknown command by name, as `"<name>": no such command`.
- Refuse a move between two names of the same file, and a move of a folder into its own contents under another spelling of the folder's name.
- Refuse the second of two pending moves onto one destination after the first is approved, because the destination no longer holds the item of its request.
- Refuse `saferm config --setup` when something other than a file is at the configuration path.
- Show each action's source and destination paths, reason, and requester in its row of the desktop app's list. **View details** opens the rest in a row directly under the action, in place of the details panel.
- Go to the action's row from `saferm-app --review <id>` and from a notification's **Review**: the app shows the page that holds the action, clears a filter that hides it, and puts keyboard focus on its row.
- Open **New operation** in the desktop app's sidebar to show **Delete…** and **Move…** beneath it. Each opens its own form, in place of one form with a type switch. The app records its requests with the requester `GUI` and no description.
- Give every control of the desktop app's sidebar one layout, a symbol followed by its name, with new symbols for **Operations** and **History cleanup**.
- Ask once in the desktop app, after you submit, before a move or a restore replaces an existing item. A restore onto an item that a review rule protects shows one notice that names the pending delete, and sends no notification for it.
- Show one SafeRM dialog at a time in the desktop app. Errors appear in the app's own message, together with any actions that were recorded, in place of system alerts. SafeRM Notify shows no dialogs of its own.
- Show the version once in **About SafeRM** on macOS, the same version that `saferm version` prints.
- Lead each row of the desktop app's list with the action's ID and the request date over the time, show the action's type as a symbol and its status as a chip, and give the requester a column of its own.
- Show **Approve**, **Deny**, **Restore**, and **View details** as icon buttons in each row, with **Approve** first. A row whose action has no details has no **View details**.
- Show **Permanently delete selected (N)** above the desktop app's list, and only while rows are checked.
- Make the desktop app's forms compact: each field shows its name until it is filled, an arrow marks the destination of a move, the submit button carries the **Delete** or **Move** symbol, and a cross in the corner cancels.
- Set the path apart in the question that the desktop app asks before a replacement, and wrap a long path inside the question.
- Use the Source Sans 3 typeface for all text of the desktop app. The app includes the typeface's license.

### Removed

- Remove `--overwrite` from `saferm move` and `saferm restore`. A yes answer or `--force` is all that a replacement needs.
- Remove the requester and description fields, the type switch, and the replacement checkboxes from the desktop app's forms.
- Remove **Reload**, **Force Reload**, and **Paste and Match Style** from the macOS menu bar. A reload discarded what an open form held.
- Remove the **Operations** heading and its introduction from the desktop app.
- Remove **Permanently delete** from an action's details in the desktop app. To erase one item, check its row and use **Permanently delete selected (N)**.
- Remove the time of the last update from an action's details in the desktop app, and the trash directory and trash item ID unless an operation on the delete was interrupted.
- Remove the unnamed close button from the corner of the desktop app's dialogs. **Cancel**, **Close**, and Escape dismiss them.

### Fixed

- Report a failed transfer once. The error repeated the source path and the cause.
- Keep a failed settings save visible in the desktop app after you leave the Settings page.
- Show where an item is when SafeRM carried out a delete or move but could not record it: the desktop app's error names the trash item and trash directory, or the destination.
- Draw every space of a path in the desktop app, so that two names that differ only in their spaces look different in the list and in the question before a replacement.
- Show the keyboard focus indicator on every control of the desktop app in light and dark mode, and keep a focused control clear of the list's headings.
- Name the **Previous page** and **Next page** buttons of the desktop app's list for assistive technology.
- Reach every button of the desktop app with Tab on macOS, whether the system's **Keyboard navigation** setting is on or off.

## [0.1.0] - 2026-11-26

First public release. SafeRM gives AI coding agents a safer alternative to `rm` and `mv`, with deletes and moves that can be reviewed and restored, on macOS, Linux, and Windows.

### Features

- Recoverable deletes and moves from the terminal. `saferm delete` moves an item to a trash directory, and `saferm move` records the item's original path. `saferm restore` returns the item to that path.
- Each action is recorded with the reason that the agent states, and optionally with a requester name and a description given with `--requester` and `--description`. `saferm list` and `saferm view` show the history, and `saferm list` filters it by type and status.
- Restorable overwrites. With `--overwrite`, `saferm move` first moves the item at the destination to trash, so the replaced item can be restored too. The CLI asks for confirmation unless `--force` is given. `saferm restore --overwrite` does the same for an item that now occupies the original path.
- Review rules for sensitive paths. A delete or move that matches a pattern in the `require-review` list stays pending, with the item in place, until you approve or deny it with `saferm dispose` or in the desktop app. A pattern names an item or a path and accepts `*`, `?`, `**`, character sets, and `{a,b}` alternatives.
- Trash and history maintenance. `saferm purge` permanently erases selected items from trash, and `saferm cleanup` removes history records whose retention period has passed. Cleanup never removes files.
- Output for agents and scripts. Each command prints the ID and status of its actions, and `-j`/`--json` writes results and errors as JSON.
- SafeRM App, a desktop app with the same features as the CLI. It lists every action with pending requests first, and you can approve or deny requests, restore items, purge trash, and edit settings there.
- SafeRM Notify, an optional background program that shows each pending request as a desktop notification with **Approve**, **Deny**, and **Review**. The desktop app's first launch sets SafeRM Notify to start at login.
- Configuration file at `~/.saferm/config.toml` that sets the trash directory, the retention period, and the review rules. `saferm config` shows the settings in effect, and `saferm config --setup` writes the file with the built-in values. The desktop app's **Settings** page edits the same file.
- Install scripts for macOS and Linux (`install.sh`) and Windows (`install.ps1`), which verify each package's checksum before they install it.
- Native packages: a DMG for macOS 13 or later on Intel and Apple Silicon, DEB and RPM packages for Linux on AMD64 and ARM64, and a per-user installer for Windows on AMD64 and ARM64.

[unreleased]: https://github.com/shdeen/saferm/compare/v0.2.1...HEAD
[0.2.1]: https://github.com/shdeen/saferm/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/shdeen/saferm/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/shdeen/saferm/releases/tag/v0.1.0

Revised 2026-12-06
