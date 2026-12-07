# Notifications

SafeRM Notify (`saferm-notify`) is installed with the desktop app. It runs in the background and shows each pending request as a desktop notification that you can act on without opening the app. Pending requests don't depend on it: they stay in the history, where `saferm list --status pending` and the app's **Operations** page show them.

## Start at login

On macOS and Linux, the first launch of the desktop app sets SafeRM Notify to start when you log in. On Linux, the app also starts it right away.

On Windows, the first launch asks whether to start SafeRM Notify now and whenever you sign in. **Yes** creates the startup entry and starts SafeRM Notify. **No** leaves SafeRM Notify off, and the app doesn't ask again. If you close the app before you answer, the next launch asks again.

| Platform | Login entry |
| --- | --- |
| macOS | A login item named **SafeRM Notify**, inside the SafeRM app bundle. You may need to approve it in System Settings. |
| Windows | A startup entry for your user account. |
| Linux | An autostart entry named **SafeRM Notify** in your autostart folder, usually `~/.config/autostart`. |

The app creates the login entry only once. If you later disable the entry, the app doesn't turn it back on.

On its first start, SafeRM Notify asks for permission to show notifications. If you refuse, it keeps receiving requests, and you can allow notifications later in your system settings without restarting it.

## When a notification appears

A notification appears whenever SafeRM records a pending request: a delete or move that needs approval under a review rule, or the pending delete of an existing item that a move or restore would replace. If a request is decided before its notification can appear, no notification is shown. Actions that complete at once don't produce notifications. A pending request made through the `saferm` command produces none when `cli-no-notify = true`; see [Settings](configuration.md#settings).

The notification names the action's type and the item, and the requester when the request gave one.

| Action | Effect |
| --- | --- |
| **Approve** | Carries out the request on the item that it was made for. |
| **Deny** | Refuses the request. The item stays where it is. |
| **Review** | Opens the desktop app at the request, and decides nothing. |

On Linux, these buttons appear only if your desktop's notification service supports notification actions.

Clicking the notification also opens the desktop app at the request. See [Open an action from a notification](desktop.md#open-an-action-from-a-notification).

**Approve** and **Deny** finish without opening the app when the decision can be carried out at once. SafeRM Notify opens the app, or brings the running app to the front, in two cases:

- The request is a move whose blocker is still pending. Nothing has changed yet. The app asks whether to decide both actions, and decides them only after **Yes**; see [Decide a move and its blocker](replacements.md#decide-a-move-and-its-blocker). If the move or its blocker was decided elsewhere before the app opened, the app asks nothing and shows the action with its current buttons.
- The decision failed, for example because the request was already decided elsewhere or the item changed. The app names the action and shows the error and the actions that the attempt left recorded, even when the action itself is no longer in the history. It doesn't repeat the decision.

SafeRM Notify shows no dialogs of its own. If it can't open the app, it records the error in `~/.saferm/notifications.log`.

A restore that you start in the desktop app can leave a pending delete of the item at the original path. The app shows that request itself, so SafeRM Notify shows no notification for it.

## Stop or disable SafeRM Notify

```sh
saferm-notify --quit
```

`--quit` stops the running SafeRM Notify. On macOS and Linux, `saferm-notify` isn't on your `PATH`, so run it by the full path that [If notifications don't appear](#if-notifications-dont-appear) lists. If SafeRM Notify isn't running, the command exits with status 2. On Windows, if SafeRM Notify doesn't stop, the command exits with status 1.

Running `saferm-notify` without options starts SafeRM Notify if it isn't already running.

Stopping SafeRM Notify doesn't stop it from starting at your next login. To prevent that, disable **SafeRM Notify** in your system's login or startup settings.

## If notifications don't appear

Check that SafeRM Notify is running and that your system allows its notifications.

| Platform | Executable | Check that it is running |
| --- | --- | --- |
| macOS | `/Applications/SafeRM.app/Contents/Library/LoginItems/SafeRM Notify.app/Contents/MacOS/saferm-notify` | `pgrep -x saferm-notify` |
| Windows | `AppData\Local\Programs\SafeRM\saferm-notify.exe` in your profile | `Get-Process saferm-notify` |
| Linux | `/usr/lib/saferm/saferm-notify` | `pgrep -x saferm-notify` |

`pgrep` prints a process ID when SafeRM Notify is running, and prints nothing when it isn't. `Get-Process` reports an error when it isn't running. To start SafeRM Notify, run its executable. If you installed SafeRM with `SAFERM_INSTALL_DIR`, the executable is under that folder instead.

If SafeRM Notify isn't running, requests are still saved, without a notification. If it is running but can't be reached, the command that created the request warns on standard error that the notification is unavailable, and the request is still saved.

The desktop app and SafeRM Notify record their errors in `~/.saferm/notifications.log`. SafeRM never shortens or removes this file.

Revised 2026-12-06
