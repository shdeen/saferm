# Desktop app

The desktop app is where you watch what your agents did: review their actions, decide pending requests, restore items, permanently delete trash, and edit settings. It runs the same file operations as the CLI and shares its history and configuration. A request made in the app is recorded with the requester `GUI` and no description, and the app always asks before it replaces an item.

Only one copy of the app runs at a time; opening it again brings its window to the front. On macOS, closing the window quits the app. SafeRM Notify is a separate program and keeps showing pending requests.

`saferm-app --review <id>` shows one action in the list, in the running app or in a new window. The **Review** action of a notification uses it; see [Open an action from a notification](#open-an-action-from-a-notification).

## Sidebar

The sidebar begins with **New operation**. Select it to show **Delete…** and **Move…** beneath it. They hide again when you choose one, select **New operation** once more, press Escape, or click elsewhere. Below it are **Operations**, **History cleanup**, **Help**, a switch between dark and light mode, and **Settings**. In a narrow window the sidebar shows the symbols alone. The app follows the system appearance until you pick a mode, then remembers your choice.

Many controls in the app are symbols. Each shows its name when you point at it or move keyboard focus to it.

## Operations page

The **Operations** page lists every action. Pending actions come first, then the newest. The page refreshes on its own and after each change you make, and **Refresh** reloads it on demand.

- **Status** filter: all statuses, or one status.
- **Operation type** filter: all types, Delete, or Move.
- **Page size**: 20, 50, or 100 actions. Changing a filter or the page size returns to the first page. The page size is separate from the `list-limit` setting, which applies to `saferm list` only.

Each row shows the action's ID, the request date and time, the action's type, the source path, the destination path of a move, the reason, the requester when the action has one, the status, and the buttons that apply:

| Status | Buttons |
| --- | --- |
| Pending | **Approve**, **Deny** |
| Completed or failed | **Restore** |
| Denied, restored, or purged | None |
| In progress or interrupted | None |

A long path is shortened in the list. To see the whole path, point at it or move keyboard focus to it.

Completed and failed deletes have checkboxes. While rows are checked, **Permanently delete selected (N)** appears above the list and acts on the checked rows of the current page.

## Action details

**View details** on a row shows whichever of these the action has: the review rule that requires approval, the blocker that a move waits for, the description, the recorded errors, the decision, the last operation, and the time of the resolution. An action marked in progress shows a warning, and a delete in that state also shows its recorded trash directory and trash item ID; see [Interrupted or ambiguous operations](troubleshooting.md#interrupted-or-ambiguous-operations). A row whose action has none of these has no **View details**.

## Create a delete or move

**New operation** in the sidebar opens to show **Delete…** and **Move…**. Each opens its own form. Enter the source path and a reason, and for a move the destination path. You can type each path, or pick it with **Choose file** or **Choose folder**. The pickers show hidden files. To move an item to a path that doesn't exist yet, type the path. **Cancel** closes the form and records nothing.

The app records the action with the requester `GUI` and no description. A file moved to an existing folder goes into that folder under its own name.

For a move onto an existing item, the app asks, after you submit, before it replaces that item. After **Yes**, the item that was there, the occupant, goes to trash as a delete of its own, and review rules apply to it and to the item that you move; see [Replacing an existing item](replacements.md). After **Cancel**, nothing changes. The app has no equivalent of `--force`.

A request that needs approval is recorded as pending and appears at the top of the **Operations** page. If SafeRM couldn't read a folder inside the item, the app shows the warning that names the folder. While the review rules hold a malformed rule, the app shows the error that names the rule, together with the pending action that it recorded. See [Which requests need approval](review-rules.md#which-requests-need-approval).

If the delete or move fails, the app shows the error and any actions that were recorded. If a move was carried out but SafeRM could not record it, the message shows the source path and the destination, where the item now is.

## Approve, deny, and restore

**Approve** and **Deny** act at once. Approving carries out the request on the item that it was made for: a delete sends that item to trash, and a move sends it to its destination. For a move whose blocker is still pending, the app first asks whether to decide both; see [Decide a move and its blocker](replacements.md#decide-a-move-and-its-blocker). After a decision, the row shows the new status. A decision that fails shows its error, and the request stays as its row shows it.

**Restore** shows the original path and asks you to confirm. A failed action is restored only while its original path is free; when another item occupies that path, the app shows the error and changes nothing. For a completed action whose original path is occupied, the app asks before it replaces that item:

- After **Yes**, the occupant goes to trash as a delete of its own, and the original item returns.
- After **Cancel**, nothing changes.
- If a review rule protects the occupant, its delete is pending and the restore stops. The app shows that delete's ID and rule, and SafeRM Notify shows no notification for it. Approve the delete to send the occupant to trash, then use **Restore** again; the app never restores for you. If you deny the delete, the occupant stays, and the original item can still be restored later.
- If the restore fails after the occupant was moved to trash, the message lists the occupant's delete, which you can restore. If SafeRM could not record that delete, the message shows the occupant's original path, its trash item ID, and the trash directory that holds it.

See [Restore an item](recovery.md#restore-an-item) and [A restore to an occupied path](replacements.md#a-restore-to-an-occupied-path).

## Open an action from a notification

**Review** on a notification, or a click on the notification, opens the app at that action, with its details open. The app clears a filter that would hide the action. The row has the buttons for the action's status at that moment, so an action that was decided in the meantime has no **Approve** or **Deny**. If the action is no longer in the history, the app says so and names its ID. Opening an action this way closes a dialog that is open in the app, including a form that you have not submitted. Nothing is sent.

**Approve** and **Deny** on a notification usually finish without the app. The app opens only when the decision needs your answer or fails; see [When a notification appears](notifications.md#when-a-notification-appears).

## Permanently delete

**Permanently delete selected (N)** lists the IDs and paths of the checked rows and asks for confirmation. To erase one item, check its row alone. The items are erased from trash and can't be restored. Their history records stay. If some items fail, the app lists the failures and the actions that were purged.

## History cleanup

**History cleanup** removes eligible history records; check **Include orphaned records** to also remove records whose items are missing. Cleanup never removes files. The app reports how many records were removed. See [Clean up history](recovery.md#clean-up-history).

## Settings

The Settings page edits `~/.saferm/config.toml` and saves each change automatically. Saving rewrites the whole file in the app's layout, which drops comments and custom formatting. If no file exists, the first save creates one. See [Configuration](configuration.md).

- **Configuration source** shows the file's path, or **Embedded defaults** when there is no file. **Open** opens the file in your default editor.
- **Trash directory** accepts only an existing folder, chosen with **Change** or typed in. A missing folder isn't saved. Before changing it, read [Move the trash directory](recovery.md#move-the-trash-directory).
- **History retention (days)** accepts a whole number, 0 or more.
- **CLI text list limit** is the `list-limit` setting: the most actions that `saferm list` shows as text. It accepts a whole number, 0 or more, and 0 shows every action.
- **Don’t send notification for CLI actions** is the `cli-no-notify` setting. When it is checked, a pending request made with the `saferm` command produces no notification.
- When the file sets a trash directory, retention period, list limit, or notification setting that SafeRM can't use, the page shows the built-in value in that field and an error below it that names the value from the file. The next save writes the values shown. See [Missing and unusable values](configuration.md#missing-and-unusable-values).
- **Paths requiring review** has one row per rule. **Add** adds a row, and **Remove** removes the row that you last selected. The app doesn't save a malformed rule: the row keeps your text and is marked once you leave it, and the file keeps the rule that the row last saved. A malformed rule that the file already holds is marked when the page opens. See [Review rules](review-rules.md).
- **Reset to defaults** replaces the settings with the built-in values, after confirmation when a file exists. It works even when the current file can't be read, so it can repair a broken file.
- If a change can't be saved, the app shows the error, also when you have already left the Settings page.

## Help and version

The **Help** page shows the version of the app, which is the version that `saferm version` prints, and **Learn More**, which opens the SafeRM documentation in your browser.

On macOS, **About SafeRM** shows the same version, and **Help → Learn More** in the menu bar opens the documentation.

Revised 2026-11-28
