# Replacing an existing item

A move or a restore onto an occupied path overwrites nothing. The item that is already there, called the occupant, goes to trash first as a delete of its own. You can restore that delete like any other.

## A move onto an existing item

When an item already occupies the destination, the CLI asks before it replaces that item, with no as the default answer. The desktop app asks the same question after you submit the move.

- After a yes, SafeRM deletes the occupant to trash as a separate action, then moves the source into place.
- After a no, an empty answer, or no answer, nothing changes.

`-f` (`--force`) skips the question in the CLI. The desktop app always asks.

A yes covers the item that was there when SafeRM asked. If another item takes the destination, or the item changes or is removed, while the question is open, the command fails and changes nothing.

For a file moved to an existing folder, the occupant is the item of the same name inside that folder, never the folder itself.

SafeRM refuses a replacement that would move the trash directory, including through a symbolic link inside the source.

## The two actions of a replacement

A replacement creates two actions: the move, and the occupant's delete, which is called the move's blocker. The blocker carries the move's reason, requester, and description. The move gets the lower ID and is listed first in the result. `saferm view` and the desktop app's **View details** show a move's blocker.

The two actions don't succeed or fail together. The occupant can already be in trash while the move is pending, denied, or failed. Check both actions before you retry either one.

## Review rules and replacements

Review rules apply to each action separately. The occupant's delete is checked like any other delete, including the occupant's contents. The move's destination is checked only through that delete, with these results:

| Occupant's delete needs approval | Move needs approval | Result |
| --- | --- | --- |
| No | No | The occupant goes to trash, then the source moves. |
| No | Yes | The occupant goes to trash, and the move is pending. |
| Yes | No | The occupant's delete is pending, and the move waits for it. |
| Yes | Yes | Both are pending. |

`saferm move` exits with status 0 only in the first case. In the other three it exits with status 1 and prints both actions.

## Decide a move and its blocker

If you decide the move while its blocker is still pending, SafeRM asks whether to decide both, with no as the default answer. Approving both sends the occupant to trash and then carries out the move, even if the move needed approval of its own. Denying both leaves both items in place.

If you decide the blocker by itself:

- Approving it sends the occupant to trash. A waiting move that needed no approval of its own then runs. A move that did need approval stays pending.
- Denying it denies every move that waits for it. So does a failure while carrying it out.

Denying a move doesn't bring back an occupant that is already in trash. Restore the occupant's delete for that.

## When an item changes before approval

A pending delete of an occupant is for the item that was there when the move was requested. If another item takes that path before you approve, approval fails. That also happens to the second of two pending moves onto one destination, once the first has been approved. Deny the request and make it again for the item that is there now.

The moving source is checked in the same way when its move runs. If you approve a move together with its occupant's delete, or approve the delete alone, the occupant can go to trash and the move can then stop because its source changed. The result lists both actions: the completed delete, which says where the occupant is kept, and the move, still pending.

## A restore to an occupied path

When another item occupies the original path, `saferm restore <id>` asks before it replaces that item, with no as the default answer. The desktop app asks the same question after you choose **Restore**.

- After a yes, SafeRM deletes the occupant to trash as a new action, whose reason names the restored action, and restores the original item. The result lists the new delete before the restored action.
- After a no, an empty answer, or no answer, nothing changes, and the command exits with status 1.

`-f` (`--force`) skips the question in the CLI. The desktop app always asks.

Only a completed action can replace an occupant. A failed action can't, even with `--force`.

If the occupant's delete needs approval under a review rule, it is pending and the restore stops. The occupant stays where it is, the original item stays where SafeRM keeps it, and the command exits with status 1. The error names the pending delete's ID and its rule. Approve or deny that delete, then run the restore again. SafeRM never runs it for you. After an approval, the path is free and the restore needs no replacement. After a denial, the path is still occupied, and the next restore asks again.

## Undo a replacement

To undo a move that replaced an item, restore the move first, which frees its destination. Then restore the occupant's delete:

```sh
saferm restore <move-id>
saferm restore <delete-id>
```

This order assumes that the move completed. If the move is pending, denied, or failed, check where both items actually are before you restore either one.

Revised 2026-11-28
