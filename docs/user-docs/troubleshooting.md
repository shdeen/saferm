# Troubleshooting

## Before retrying a failed operation

A failed command can still have changed files, especially a replacement or a purge of several items. Before retrying:

1. Run `saferm view <id>`, or use **View details** on the action's row in the desktop app, and read its recorded errors.
2. Check the actual locations: the source, the destination of a move, and the trashed item of a delete. If `trash-path` has changed since the delete, check both trash directories.
3. For a replacement, check the move and the occupant's delete separately.

Don't add `--force` just to get past a conflict. It replaces an existing item without asking, which creates a further delete.

## Interrupted or ambiguous operations

An action marked **In progress or interrupted** is either still running in another SafeRM process, or was cut off by a crash or power loss. SafeRM also refuses an operation on an action that another process changed in the meantime.

Wait for any running operation to finish and refresh the history. If the mark stays, check the recorded locations to see what actually happened, and deal with the files directly. SafeRM has no command that clears the mark. A marked action can't be decided, restored, or purged, and cleanup keeps it.

A copy between filesystems that was cut off can leave a partial copy at its destination, with the source intact. Compare the two before keeping or discarding either. After Ctrl-C, if a transfer had started, check the results in the same way.

If an error says that the filesystem operation succeeded but its result couldn't be saved, the history doesn't match the files. Check the source and destination before running anything else, and keep the history database and the trash as they are.

SafeRM also refuses an operation when the recorded files don't show that it is safe, for example a restore of a failed action onto an occupied path. It keeps the record. Check the files.

## Common problems

### A command exited with status 1 and printed no error

The command recorded a pending request, or a confirmation was declined or got no answer. Standard output says which: it holds the pending action, or a notice that the command was canceled.

### A delete or move returned pending

The command exits with status 1 and prints the pending action. The request is recorded, so don't run it again. One of these holds:

- A review rule protects the item, a folder above it, or an item inside it.
- SafeRM couldn't read a folder inside the item, and a rule could protect something in that folder. The command prints a warning that names the folder.
- The list of review rules holds a malformed rule. The command reports it as an error.
- The move is waiting for its occupant's delete.

`saferm view <id>` shows the rule and the blocker. See [Which requests need approval](review-rules.md#which-requests-need-approval).

### Approval fails and the request stays pending

The source no longer exists, the source is no longer the unchanged item that the request was made for, or the destination has been taken. Whatever is at the path stays in place.

Read the actions that the command returned before you retry. When a move is approved together with the delete of its occupant, that delete can already be complete, and its action says where the occupant is kept. Then fix the paths and approve again. For a changed or replaced source, deny the request and make it again for the item that is there now.

### A move is refused because its paths overlap

SafeRM refuses a move when the source and destination are the same, when one contains the other, or when the move would relocate SafeRM's trash directory or history database. Two names of one file count as the same path. So do a folder and a path that reaches it under another spelling.

### A restore or purge can't find a deleted item

Restore and purge look in the current `trash-path`, which may differ from the directory that the item was deleted to. Compare the trash directory that `saferm view` shows for the action with the one that `saferm config` shows. See [Move the trash directory](recovery.md#move-the-trash-directory). Don't run `cleanup --orphans` until the item is found.

### A restore asks you to approve another delete

The original path is occupied, and the occupant's delete needs approval. The error names that delete's ID and its rule. Approve or deny the delete, then run the restore again with the original ID. If you deny it, the original path stays occupied.

### A restore says the item is still pending approval

The action that you tried to restore hasn't been decided, so nothing has moved. Decide it with `saferm dispose <id> approve` or `saferm dispose <id> deny`. A denied action has nothing to restore.

### An action can't be restored, purged, or decided

The action's type or status doesn't allow it. Restore takes a completed or failed delete or move. Purge takes a completed or failed delete. `dispose` takes a pending action. An action marked in progress allows none of them.

### An action's ID isn't found

No action has that ID, or history cleanup removed its record.

### A purge or cleanup reports that part of it failed

Purge and cleanup handle each record separately, so the rest were still processed. Read the problems and the results in the output before you retry.

### Cleanup didn't free any trash

Cleanup removes history records, never files. A completed delete whose item is still in trash is kept at any age. Purge the item to erase it. See [Restore and clean up](recovery.md).

### Every delete and move is pending and reports a malformed review rule

The list of review rules holds a malformed rule, such as one with an unclosed `[`. The error names it. Until you fix or remove that rule, every delete and move is recorded as pending and exits with status 1, and `saferm config` reports the same error. In the desktop app, the Settings page marks the rule's row. See [Empty and malformed rules](review-rules.md#empty-and-malformed-rules).

The requests recorded in the meantime stay pending. Approve or deny each one.

### The configuration can't be read

Check `~/.saferm/config.toml` for permissions, a broken symbolic link, or invalid TOML. `saferm help` and `saferm config --default` still work. Fix the file by hand, or reset it with **Reset to defaults** in the desktop app or `saferm config --setup --reset`. A reset replaces every setting, including `trash-path` and `require-review`.

### The history database can't be used

SafeRM couldn't open, read, write, or close its history database, `~/.saferm/saferm.sqlite`. Keep the database as it is.

### A command failed while printing its results

The operation may still have run. Check the history with `saferm list` before you run the command again.

### No notification appears

See [If notifications don't appear](notifications.md#if-notifications-dont-appear). The request is saved either way. A warning that a notification is unavailable is a warning only.

## Concurrent operations

Several `saferm` commands can run at once, alongside the desktop app. If another process changed the action first, SafeRM refuses the operation. Reread the action before you decide what to do.

Revised 2026-11-28
