# Review requests

Review rules name the sensitive items that SafeRM holds for your decision. When a delete or move would affect an item that a rule protects, SafeRM records the request as `pending` and leaves the item in place until you approve or deny it.

## Add a review rule

The list of rules starts empty, so no request needs approval until you add a rule. Add one in either place:

- In the desktop app, open **Settings**. Under **Paths requiring review**, select **Add** and type the rule.
- In `~/.saferm/config.toml`, add the rule to the `require-review` list. `saferm config --setup` creates the file.

```toml
require-review = ["~/Documents/contracts/", "*.pem", "**/{secrets,credentials}/"]
```

A rule describes an item by its name or by its path. A rule that matches a folder protects everything inside that folder.

| Rule | Protects |
| --- | --- |
| `*.pem` | Every item whose name ends in `.pem`, in any folder. |
| `.git/` | Every folder named `.git`, and everything inside it. |
| `~/Documents/contracts/` | That folder and everything inside it. |

[Review rules](review-rules.md) gives the full syntax with examples, and says which requests a rule holds.

## Decide a pending request

You can decide a pending request in three places:

- **Desktop app:** pending requests are listed first on the **Operations** page. Select **Approve** or **Deny** on the request's row. See [Desktop app](desktop.md).
- **Notification:** SafeRM Notify shows each pending request as a desktop notification with **Approve**, **Deny**, and **Review**. **Review** opens the request in the desktop app. See [Notifications](notifications.md).
- **CLI:** list the pending requests, look at one, and decide it:

  ```sh
  saferm list --status pending
  saferm view <id>
  saferm dispose <id> approve    # or: saferm dispose <id> deny
  ```

The request's details show the source, the destination of a move, the reason, the requester, and the rule that requires approval.

The `saferm delete` or `saferm move` that recorded the request exits with status 1, because it did not finish. The request is recorded once, so the command must not be run again.

## What approving and denying do

Approving carries out the delete or move on the item that the request was made for. SafeRM records that item with the request: which file or folder it is, its type, its modification time, and a file's size. Approval fails, and the request stays pending so that you can still deny it, when:

- the source has disappeared;
- the source is a different item, or the same item has changed since the request;
- the destination has been taken.

For a folder, SafeRM checks the folder itself. Adding, removing, or renaming something directly inside it counts as a change. An edit to a file deeper inside does not.

Denying leaves the item untouched. A request can be decided only once.

Approval doesn't check the rules again, and changing the rules doesn't affect requests that are already recorded.

## A move that waits for another request

A move onto an existing item creates two actions: the move, and a delete of the item that it replaces. Review rules apply to each one separately, so either can be pending, and the move can wait for the delete. When you decide such a move, SafeRM asks whether to decide both. See [Replacing an existing item](replacements.md).

Revised 2026-11-28
