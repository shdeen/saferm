# How deletes and moves work

SafeRM records every delete and move as an action, with a numeric ID, the reason given, and the paths involved. IDs are never reused. `saferm help delete` and `saferm help move` give the command syntax.

## Delete

A delete moves the item into the trash directory under a unique name, so items with the same original name never collide. The action records the original path and the trashed item's ID. SafeRM creates the trash directory on the first delete.

SafeRM refuses to delete its trash directory, its history database, or a folder that contains either one.

## Move

A move records its source and destination, so `saferm restore` can move the item back. The destination is the item's full new path, including its name, with one exception: a file moved to an existing folder goes into that folder under its own name, and the action records that full path. The destination's parent folder must exist. The source and destination must differ, and neither may contain the other. SafeRM refuses to move its history database or a folder that contains it.

An ordinary move doesn't use the trash. When an item already occupies the destination, SafeRM asks before it replaces that item, and the replaced item goes to trash as a delete of its own. See [Replacing an existing item](replacements.md).

## Paths

- A relative path is resolved against the working directory of the program that runs the operation.
- A leading `~` stands for your home folder.
- Symbolic links in parent folders are resolved. A symbolic link at the end of the path is not followed: SafeRM deletes or moves the link itself. A broken link counts as an existing item.
- History stores the resolved absolute path. For how review rules are checked against an item, see [Review rules](review-rules.md).

## Moves between filesystems

Within one filesystem, SafeRM renames the item in one step. Across filesystems, it copies the item and removes the source only after the copy is complete and written to disk. If the copy fails, the source stays, but a partial copy may remain at the destination or in trash.

A copy between filesystems handles regular files, folders, and symbolic links. It refuses special files such as named pipes and devices. It keeps permissions, as narrowed by your `umask`, but not timestamps or ownership.

Ctrl-C stops a copy in progress, and SafeRM still records the outcome. A crash or power loss during an operation can leave the action marked in progress; see [Interrupted or ambiguous operations](troubleshooting.md#interrupted-or-ambiguous-operations).

## Action statuses

| Status | Meaning |
| --- | --- |
| `completed` | The delete or move was carried out. |
| `pending` | Waiting for approval. Nothing has moved. |
| `denied` | The request was denied. Nothing moved. |
| `restored` | The item was returned to its original path. |
| `purged` | The trashed item was permanently erased. |
| `failed` | The latest operation on the action failed. |

`failed` describes the latest operation, which may be a restore rather than the original delete or move. A failed action can often still be restored. Its details show the recorded errors.

Separately from its status, an action can be marked in progress. A marked action can't be decided, restored, or purged.

In JSON output, a status is a number; see [Action object](cli-output.md#action-object).

Revised 2026-11-28
