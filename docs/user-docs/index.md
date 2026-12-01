# SafeRM documentation

SafeRM gives AI coding agents a safer alternative to `rm` and `mv`. An agent runs `saferm delete` or `saferm move` like any other shell command. SafeRM records each delete and move with the agent's stated reason, and you can restore it later. Review rules hold changes to sensitive paths until you approve or deny them.

SafeRM doesn't intercept `rm`, `mv`, or other programs that change files. It protects the deletes and moves that are made through `saferm`, so direct your agent to use it. See [Agent setup](agents.md).

## How changes stay recoverable

- **Delete:** the item goes to SafeRM's trash directory, and its original path is recorded.
- **Move:** the original path is recorded, so the move can be reversed. If an item already occupies the destination, that item goes to trash first, as a delete of its own, instead of being overwritten.
- **Restore:** the item returns to its original path. If another item now occupies that path, that item goes to trash first.
- **Review rules:** when a delete or move affects an item that a rule protects, it stays pending, with the item in place, until you approve or deny it.

Trash is never emptied automatically. Only purging items from trash and cleaning up history are permanent, and cleanup removes the records that are needed to reverse moves. See [Restore and clean up](recovery.md).

## The three SafeRM programs

| Program | What it does |
| --- | --- |
| `saferm` | The CLI, for agents and for you. Agents use it to delete and move files. You can use it to list, decide, restore, purge, and clean up, as the desktop app does. |
| SafeRM (`saferm-app`) | The desktop app, for monitoring actions, deciding pending requests, restoring items, permanently deleting trash, and editing settings. |
| SafeRM Notify (`saferm-notify`) | Installed with the desktop app. It shows each pending request as a desktop notification that you can approve or deny. |

The CLI and the desktop app run the same file operations and share one configuration and one action history for your user account. A request that an agent makes at the command line appears in the desktop app, and a decision made from a notification shows in both.

## Start

- [Quickstart](quickstart.md): install SafeRM, instruct your agent, and try a delete, a restore, and a review rule.
- [Install SafeRM](installation.md): the install command for each system, versions and locations, upgrading, and uninstalling.
- [Agent setup](agents.md): the instruction for your agent, and blocking direct `rm` and `mv`.

## Use

- [Review requests](review.md): add review rules and decide pending requests.
- [Review rules](review-rules.md): the rule syntax, and which requests need approval.
- [Restore and clean up](recovery.md): restore items, permanently delete trash, clean up history, and move the trash directory.
- [Desktop app](desktop.md): the app's pages and controls.
- [Notifications](notifications.md): SafeRM Notify, its notifications, and what to check when none appear.
- [Troubleshooting](troubleshooting.md): what to check after a failure.

## Reference

- [How deletes and moves work](file-operations.md): trash, paths, moves between filesystems, and action statuses.
- [Replacing an existing item](replacements.md): what happens when a move or a restore lands on an occupied path.
- [Configuration](configuration.md): the settings and the files in `~/.saferm`.
- [Command line](cli.md): commands, options, confirmations, and exit status.
- [CLI output and JSON](cli-output.md): result shapes, JSON fields, and use in scripts.

Revised 2026-11-29
