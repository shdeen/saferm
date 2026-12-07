# Quickstart

## 1. Install SafeRM

On macOS, with Homebrew:

```sh
brew install --cask shdeen/tap/saferm
```

On Windows, in PowerShell:

```powershell
irm https://saferm.app/install.ps1 | iex
```

On Linux, or on macOS without Homebrew:

```sh
curl -fsSL https://saferm.app/install.sh | sh
```

Then open SafeRM once from your applications menu. On macOS and Linux, its first launch sets SafeRM Notify to start when you log in. On macOS, approve the login item and notifications in System Settings if asked. On Windows, the first launch asks whether to start SafeRM Notify now and whenever you sign in.

[Install SafeRM](installation.md) covers supported systems, package downloads, and installer options.

## 2. Give `saferm` to your agent

Add this to your agent's instruction file, such as `AGENTS.md` or `CLAUDE.md`:

```markdown
Use `saferm` for file deletes and moves. It keeps them recoverable.

- Delete: `saferm delete "<path>" "<reason>"`
- Move: `saferm move "<source>" "<destination>" "<reason>"`
- The reason should say why the change is needed.
- A `pending` result exits with status 1 and means the path needs the user's approval. The request is already recorded: report the action ID to the user, and don't run it again.
- Use `saferm help` for full usage instructions.
```

[Agent setup](agents.md) covers recording which agent made a request, and blocking direct `rm` and `mv`.

## 3. Delete a file and restore it

Run a delete yourself, as your agent would. In a terminal, create a file and delete it with a reason:

```sh
echo "try" > saferm-try.txt
saferm delete saferm-try.txt "Try SafeRM"
```

The file is now in SafeRM's trash directory. In the desktop app, the **Operations** page lists the delete with its path and reason. To put the file back, select **Restore** on its row and confirm.

In the CLI, `saferm list` shows the same history, and `saferm restore <id>` restores an action by its ID.

## 4. Hold a path for your approval

A review rule names items that SafeRM holds until you approve.

1. In the desktop app, open **Settings**. Under **Paths requiring review**, select **Add** and type `saferm-try*` in the new row.
2. In the terminal, delete the file again:

   ```sh
   saferm delete saferm-try.txt "Try a review rule"
   ```

   This time the request is recorded as pending. The command exits with status 1, and the file stays where it is.
3. In the desktop app, find the pending request at the top of the **Operations** page, and select **Approve** on its row. SafeRM carries out the delete. SafeRM Notify also shows the request as a desktop notification, where you can approve or deny it.
4. In **Settings**, select the `saferm-try*` row and select **Remove**. Then add rules for the paths that you want to protect, such as `.env*` or `**/.git/`.

Without the desktop app, run `saferm config --setup` and add the rule to the `require-review` list in `~/.saferm/config.toml`. Then decide the request with `saferm dispose <id> approve` or `saferm dispose <id> deny`.

## Next

- [Review requests](review.md) and [Review rules](review-rules.md): protect the paths that matter to you.
- [Restore and clean up](recovery.md): restoring, permanent deletion, and history cleanup.
- [Command line](cli.md): every command. `saferm help <command>` shows a command's options.

Revised 2026-12-06
