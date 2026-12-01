# Command line

Run `saferm help` for a list of commands. Run `saferm help <command>` or `saferm <command> -h` for a command's arguments and options.

## Syntax

```text
saferm [<command> [<arguments>] [<options>] | -v | --version]
```

`saferm` with no command shows the same help as [`saferm help`](#help). A command name that doesn't exist is an error, and `saferm` exits with status 1.

These options work with every command, except as noted:

| Option | Meaning |
| --- | --- |
| `-j`, `--json` | Output results as JSON. Every command except `help` accepts it, and it must follow the command name. See [CLI output and JSON](cli-output.md). |
| `-h`, `--help` | Show the command's help. |
| `-v`, `--version` | Print the SafeRM version. It is valid only without a command. See [`version`](#version). |

## Commands

| Command               | Purpose                                    |
| --------------------- | ------------------------------------------ |
| [`delete`](#delete)   | Move an item to trash.                     |
| [`move`](#move)       | Move an item and record its original path. |
| [`list`](#list)       | List actions.                              |
| [`view`](#view)       | Show one action's details.                 |
| [`dispose`](#dispose) | Approve or deny a pending action.          |
| [`restore`](#restore) | Return an item to its original path.       |
| [`purge`](#purge)     | Permanently erase trashed items.           |
| [`cleanup`](#cleanup) | Remove eligible history records.           |
| [`config`](#config)   | Show, create, or reset the configuration.  |
| [`version`](#version) | Print the SafeRM version.                  |
| [`help`](#help)       | Show help.                                 |

## delete

```text
saferm delete <path> <reason> [--requester <name>] [--description <text>]
```

`delete` moves an item to trash. If a [review rule](review-rules.md#which-requests-need-approval) requires approval, `delete` records a pending request and leaves the item in place until you approve or deny it.

If SafeRM can't read a folder inside the item, and a review rule could protect something in that folder, the request is pending. The command prints a warning that names each folder that SafeRM couldn't read. See [Folders that SafeRM can't read](review-rules.md#folders-that-saferm-cant-read).

| Option                 | Meaning                                         |
| ---------------------- | ----------------------------------------------- |
| `--requester <name>`   | Record the person or agent making the request. |
| `--description <text>` | Record more context for the request.            |

## move

```text
saferm move <source> <destination> <reason> [--requester <name>] [--description <text>] [-f|--force]
```

`move` relocates an item from `<source>` to `<destination>` and records its original path. The destination's parent folder must exist. Review rules apply as they do for `delete`.

When `<source>` is a file and `<destination>` is an existing folder, named with or without a trailing separator, the file goes into that folder under its own name: `saferm move doc.txt archive "Archive the document"` moves the file to `archive/doc.txt`. The action records that full path, and approval and restore use it. A folder or a symbolic link moved to an existing folder is not placed inside it: the folder itself is the occupied destination.

If an item already occupies the destination, `move` asks before it replaces the item; see [Confirmations](#confirmations). After a yes, the existing item is deleted to trash first. A free destination raises no question.

| Option | Meaning |
| --- | --- |
| `-f`, `--force` | Replace an existing item at the destination without asking. The existing item is still deleted to trash first, and review rules still apply. |
| `--requester <name>`, `--description <text>` | As for `delete`. |

A replacement returns two actions: the move, then the delete of the existing item. The move names that delete as its blocker. See [Replacing an existing item](replacements.md).

## list

```text
saferm list [--type <type>] [--status <status>] [--limit <count>]
```

`list` shows one line for each action: its ID, the time of the request, its type (`D` for a delete, `M` for a move), its status, its requester, its reason, and its path. A move shows its source and its destination. A long path or reason is shortened; [`view`](#view) shows it whole.

Pending actions come first. After them come the most recent of the other actions that match the options, oldest first, so the newest action is on the last line. Together they number at most 20, or the number that [`list-limit`](configuration.md#settings) sets. When `list` leaves actions out, it says how many matched.

| Option | Meaning |
| --- | --- |
| `--type <type>` | Show only `delete` or only `move` actions. |
| `--status <status>` | Show only actions with this status, given by name or number: `completed` (1), `pending` (2), `denied` (3), `restored` (4), `purged` (5), or `failed` (6). |
| `--limit <count>` | Show at most `<count>` actions in this run. `<count>` is a decimal whole number of 0 or more; `0` shows every matching action. Default: `list-limit`, initially 20. |

This order is for the text that `list` prints for people. With `--json`, `list` doesn't put pending actions first: it prints every matching action, oldest first, unless you give a `--limit` above 0. See [JSON output](cli-output.md#json-output).

## view

```text
saferm view <id>
```

`view` shows one action's paths, status, reason, requester, description, dates, review rule, blocker, decision, and recorded errors.

## dispose

```text
saferm dispose <id> (approve|deny)
```

`dispose` approves or denies a pending action. Approving carries out the request without checking the review rules again. For a move whose blocker is still pending, `dispose` asks whether to decide both. See [Decide a move and its blocker](replacements.md#decide-a-move-and-its-blocker).

## restore

```text
saferm restore <id> [-f|--force]
```

`restore` returns the item of a completed or failed action to its original path. If another item now occupies that path, `restore` asks before it replaces the item; see [Confirmations](#confirmations). After a yes, the existing item is deleted to trash first. Only a completed action can replace an existing item.

| Option | Meaning |
| --- | --- |
| `-f`, `--force` | Replace an existing item at the original path without asking. The existing item is still deleted to trash first, and review rules still apply. |

The delete of the existing item is checked against the review rules like any other delete. If it is pending, the restore stops and exits with status 1. Approve or deny that delete, then run `restore` again. See [A restore to an occupied path](replacements.md#a-restore-to-an-occupied-path).

A pending action can't be restored. Decide it with `dispose` first.

## purge

```text
saferm purge <id>...
```

`purge` permanently erases the trashed items of completed or failed deletes. It doesn't ask for confirmation, and it keeps the history records. Each ID is handled separately, so one failure doesn't stop the others.

## cleanup

```text
saferm cleanup [--orphans]
```

`cleanup` removes history records once their retention period has passed. [Cleanup eligibility](#cleanup-eligibility) lists the records that it keeps longer or removes sooner. It never removes files. It reports the IDs that it removed and any records that it couldn't process.

| Option | Meaning |
| --- | --- |
| `--orphans` | Also remove eligible records whose items are missing. |

### Cleanup eligibility

A record becomes removable `retain-period` days after its action was last resolved, subject to the table below. In the table, the item of a delete is the trashed item in the current trash directory, and the item of a move is the item at the recorded destination.

| Record | Removed by cleanup |
| --- | --- |
| Pending | Never. |
| In progress | Never. Reported as a problem. |
| Restored, purged, or denied | After the retention period. |
| Completed delete, item exists | Never. |
| Completed delete, item missing | Only with `--orphans`. |
| Completed move, item exists | After the retention period. |
| Completed move, item missing | After the retention period, or at once with `--orphans`. |
| Failed, item exists | Never. |
| Failed, item missing | After the retention period, or at once with `--orphans` if the source is also missing. |

[Clean up history](recovery.md#clean-up-history) says what to check before you run a cleanup.

## config

```text
saferm config [--default | --setup [--reset]]
```

`config` shows the settings in effect and the source of each one.

| Option | Meaning |
| --- | --- |
| `--default` | Show the built-in values without reading the configuration file. |
| `--setup` | Write the built-in values to `~/.saferm/config.toml` if the file doesn't exist. If something other than a file is at that path, `--setup` fails and leaves it there. |
| `--reset` | With `--setup`, replace an existing file after confirmation. |

`--reset` without `--setup` is invalid, and so is `--default` with another option. When the settings hold a malformed review rule, `config` shows them, reports the rule as an error, and exits with status 1. See [Configuration](configuration.md) and [Review rules](review-rules.md).

## help

```text
saferm help [<command>]
```

`help` lists the commands, or shows the syntax and options of `<command>`. `saferm --help`, `saferm -h`, and `saferm` with no command show the same list. `help` reads neither the configuration nor the history, so it works when either one is unavailable.

## version

```text
saferm version
saferm --version
saferm -v
```

Each form prints the SafeRM version and exits with status 0. Like `help`, it reads neither the configuration nor the history.

## Confirmations

The CLI asks for confirmation in these cases:

- Before `move` or `restore` replaces an existing item, unless `--force` is given. The default answer is no.
- Before it decides a move together with its pending blocker. The default answer is no.
- Before `config --setup --reset` replaces the configuration file. The default answer is yes.

The question goes to standard error. The answer is one line read from standard input.

| Answer | Effect |
| --- | --- |
| `y` or `yes`, in any letter case | Confirm. |
| Empty line | Use the default answer. |
| Anything else | Decline. |
| End of input before a full line | Decline, even when the default is yes. |
| Ctrl-C | Cancel with an error. |

Declining changes nothing and exits with status 1. With `--json`, the question and the result are JSON objects, but the answer is still a plain line. See [Confirmation questions](cli-output.md#confirmation-questions).

## Exit status

| Status | Meaning |
| --- | --- |
| `0` | The command did what you asked. This includes listing or viewing a pending action, `dispose <id> deny`, a `list` or `cleanup` that finds nothing, and `config --setup` when the file already exists. |
| `1` | The command did not finish what you asked: a delete or move that was recorded as pending, a restore that waits for a pending delete, a declined or unanswered confirmation, a failure, a partial failure, or Ctrl-C. |

Results go to standard output. Errors and questions go to standard error. A command that exits with status 1 still prints what it recorded or completed: a pending action with its ID, the actions that a replacement or a purge of several items finished, and each problem. Pending status adds no error of its own, because the result already says that the request is pending. A notification that couldn't be delivered doesn't make a command fail.

In scripts, use `--json`. After a command exits with status 1, read standard output before you decide what to do. A pending request is already recorded, so don't run it again; see [In scripts](cli-output.md#in-scripts). See [Troubleshooting](troubleshooting.md) for failures.

Revised 2026-11-29
