# Restore and clean up

## Restore an item

`saferm restore <id>`, or **Restore** in the desktop app, returns the item of a completed or failed delete or move to its original path. A deleted item is taken from the trash directory that is configured now, not the one recorded with the action. A moved item is taken from its recorded destination. A restored action can't be restored again.

Two kinds of action can't be restored:

- A pending action, because nothing has moved yet. Decide it with `saferm dispose` first.
- An action marked in progress. See [Interrupted or ambiguous operations](troubleshooting.md#interrupted-or-ambiguous-operations).

When another item occupies the original path, SafeRM asks before it replaces that item, and the replaced item goes to trash as a delete of its own. To undo a move that replaced an item, restore the move first, then the delete of the replaced item. See [Replacing an existing item](replacements.md).

## Permanently delete trashed items

`saferm purge <id>...` permanently erases the trashed items of completed or failed deletes. The history records stay. The CLI doesn't ask for confirmation. **Permanently delete selected** in the desktop app does the same for the checked rows, after confirmation. Moves can't be purged, because their items are not in trash.

SafeRM looks for each item in the trash directory that is configured now. It handles each ID separately: if one fails, for example because its item is missing, the rest are still purged, and the command exits with status 1.

## Clean up history

`saferm cleanup`, or **History cleanup** in the desktop app, removes records from history. It never removes files. A record becomes removable `retain-period` days after its action was last resolved, with the exceptions that [Cleanup eligibility](cli.md#cleanup-eligibility) lists. `--orphans`, or **Include orphaned records** in the app, also removes records whose items are missing.

Two of those exceptions matter before you run a cleanup:

- A completed delete whose item is still in trash is kept no matter how old it is. To clear its record, purge the item, then wait out the retention period.
- A completed move's record is removed after the retention period, even though the item is still at its destination. After that, SafeRM can't reverse the move.

Before you use `--orphans`, check that `trash-path` points where your trash actually is. Items left in an earlier trash directory look missing.

Cleanup reports the IDs that it removed and any records that it couldn't process, and exits with status 1 if any failed.

## Move the trash directory

Changing `trash-path` doesn't move existing trash. Restore, purge, and cleanup look for a deleted item in the directory that is configured now, not the one that it was deleted to. `saferm view` shows the directory recorded at deletion.

To move your trash:

1. Make sure that no SafeRM operation is running.
2. Move the contents of the old trash directory into the new one, and keep every item's name.
3. Set `trash-path` to the new directory.

Until the items are moved, restores and purges of earlier deletes fail, and `saferm cleanup --orphans` can remove their records even though the items still exist. Setting `trash-path` back to the old directory makes SafeRM look there again.

Revised 2026-11-28
