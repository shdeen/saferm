<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="images/saferm-logo-horizontal-dark.svg">
    <img src="images/saferm-logo-horizontal-light.svg" alt="SafeRM" width="340">
  </picture>
</p>

<p align="center">
  <b>Every file your coding agent deletes or moves stays recoverable.</b>
</p>

<p align="center">
  SafeRM gives AI agents <code>saferm delete</code> and <code>saferm move</code> to use in place of <code>rm</code> and <code>mv</code>.<br>
  Each action is recorded with the agent's reason, paths you protect wait for your approval, and what was deleted or moved can be put back.
</p>

<p align="center">
  <a href="#overview"><b>Overview</b></a> &nbsp;·&nbsp;
  <a href="#install"><b>Install</b></a> &nbsp;·&nbsp;
  <a href="#agent-setup"><b>Agent setup</b></a> &nbsp;·&nbsp;
  <a href="#review"><b>Review</b></a> &nbsp;·&nbsp;
  <a href="#recovery"><b>Recovery</b></a> &nbsp;·&nbsp;
  <a href="#command-line"><b>CLI</b></a> &nbsp;·&nbsp;
  <a href="#documentation"><b>Documentation</b></a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="images/app-operations-dark.png">
    <img src="images/app-operations-light.png" alt="The SafeRM desktop app: a list of deletes and moves requested by coding agents, two of them pending with Approve and Deny, the rest completed, denied, or restored">
  </picture>
</p>

<p align="center">
  <img src="https://img.shields.io/github/actions/workflow/status/shdeen/saferm/test-and-package.yml" alt="Build status">
  <img src="https://img.shields.io/github/license/shdeen/saferm" alt="License">
</p>

## Overview

1. **Your agent uses `saferm`.** It runs `saferm delete` or `saferm move` like any other shell command, and gives a reason.
2. **Nothing is destroyed.** A deleted item goes to a trash folder. A move is recorded, and an item that a move would replace goes to trash first.
3. **You stay in charge.** The desktop app lists every action with its reason. You approve or deny what waits for you, and restore whatever should not have gone.

SafeRM works with no configuration. It runs on macOS, Windows, and Linux, and comes in three parts that share one history and one configuration:

| Part | What it is for |
| --- | --- |
| **`saferm`** | The command line that agents use. You can use it too: it runs the same file operations on the same history as the app. |
| **SafeRM** | The desktop app, for reviewing requests and restoring items. |
| **SafeRM Notify** | Optional desktop notifications for requests that wait for your approval. |

> [!IMPORTANT]
> SafeRM does not intercept `rm`, `mv`, or any other command. Only deletes and moves made through `saferm` are recoverable, so [tell your agent to use it](#agent-setup).

## Install

### macOS

```sh
brew install --cask shdeen/tap/saferm
```

Or use the install script shown under [Linux](#linux), which works on macOS 13 or later.

### Windows

Run this in PowerShell 5.1 or later:

```powershell
irm https://saferm.app/install.ps1 | iex
```

The installer adds SafeRM to your `PATH`, including in the current PowerShell session.

The desktop app needs Microsoft Edge WebView2. If it is missing when you open SafeRM, choose **OK** to download Microsoft's Evergreen Bootstrapper, run the downloaded installer, then open SafeRM again. The CLI works without WebView2.

### Linux

```sh
curl -fsSL https://saferm.app/install.sh | sh
```

The script verifies the download with `sha256sum` or `shasum`. It installs a `.deb` package on Ubuntu 24.04 and compatible APT systems, and an `.rpm` package on Fedora 44 and compatible DNF systems.

### After installation

Open SafeRM once from your applications menu. On macOS and Linux, its first launch sets the notifier to start when you log in. On macOS, approve the login item and notifications in System Settings if asked. On Windows, the first launch asks whether to start the notifier now and whenever you sign in.

<details>
<summary><b>Where the files go, and installing the CLI alone</b></summary>

<br>

| System | Installed to |
| --- | --- |
| macOS 13 or later | `/Applications/SafeRM.app`, with the CLI linked from `/usr/local/bin/saferm` |
| Ubuntu 24.04 or a compatible APT system | `/usr/lib/saferm`, with the CLI linked from `/usr/bin/saferm` |
| Fedora 44 or a compatible DNF system | The same locations as on Ubuntu |

The CLI works without the desktop app and the notifier. To install it alone, [install Go](https://go.dev/dl/) 1.27 or later, then run:

```sh
go install github.com/shdeen/saferm/cmd/saferm@latest
```

</details>

See [Installation](https://saferm.app/docs/installation) for specific versions, other locations, package downloads, upgrading, and uninstalling.

## Agent setup

Add this to your agent's instruction file, such as `AGENTS.md` or `CLAUDE.md`:

```markdown
Use `saferm` for file deletes and moves. It keeps them recoverable.

- Delete: `saferm delete "<path>" "<reason>"`
- Move: `saferm move "<source>" "<destination>" "<reason>"`
- The reason should say why the change is needed.
- A `pending` result exits with status 1 and means the path needs the user's approval.
  The request is already recorded: report the action ID to the user, and don't run it again.
- Use `saferm help` for full usage instructions.
```

To block direct use of `rm` and `mv`, use your agent harness's permissions: [Claude Code](https://code.claude.com/docs/en/permissions), [Codex](https://learn.chatgpt.com/docs/permissions). [Agent setup](https://saferm.app/docs/agents) covers what the agent gets back and how to block the direct commands.

## Review

Every delete and move is recoverable without any setup. For paths where you want the last word before anything happens, add review rules. A delete or move that matches a rule is held as **pending** until you decide.

Add the patterns under **Settings** in the app, or run `saferm config --setup` and edit `~/.saferm/config.toml`:

```toml
require-review = ["~/.*", "**/.git/", ".env*"]
```

A pending request shows what the agent wants to do and why. Its details show what it waits for: the rule that held it, or the pending request that blocks it. **Approve** carries it out. **Deny** leaves the files alone.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="images/app-details-dark.png">
    <img src="images/app-details-light.png" alt="A pending move of .env to .env.example requested by Claude Code, with Approve and Deny, and its details showing the review rule .env*">
  </picture>
</p>

SafeRM Notify is optional. It shows a pending request as a desktop notification, where you can decide it or open it in the app. A pending request stays in the app's list until you decide it, and the **Pending** status filter shows those alone.

<table align="center">
  <tr>
    <th>macOS</th>
    <th>Windows</th>
    <th>Linux (Ubuntu)</th>
  </tr>
  <tr>
    <td><img src="images/notification-macos.png" alt="A macOS notification from SafeRM below the menu bar: Delete: config-bak.yml, requested by Claude Code, with its menu open on Approve, Deny, and Review" width="240"></td>
    <td><img src="images/notification-windows.png" alt="The same request as a Windows notification above the taskbar, with the buttons Approve, Deny, and Review" width="240"></td>
    <td><img src="images/notification-linux.png" alt="The same request as an Ubuntu notification below the top bar, with the buttons Approve, Deny, and Review" width="240"></td>
  </tr>
</table>

[Review rules](https://saferm.app/docs/review-rules) describes the pattern syntax, and [Notifications](https://saferm.app/docs/notifications) covers the notifier.

## Recovery

**Restore** returns an item to the path it came from. If another item has taken that path since a completed delete or move, SafeRM asks before replacing it, and the replaced item goes to trash, so that is recoverable too. A restore never replaces an item that a review rule protects, and an action that failed is restored only while its path is free.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="images/app-restore-dark.png">
    <img src="images/app-restore-light.png" alt="Three rows of the list: a completed delete with a Restore button, a denied delete, and a restored delete">
  </picture>
</p>

Trash and history are yours to clear. To erase deleted items for good, check their rows and choose **Permanently delete selected**. **History cleanup** removes old records and never removes files.

> [!WARNING]
> Neither can be undone. An item that is permanently deleted is gone, and once a completed move's record is cleaned up, SafeRM can no longer reverse that move. Read [Restore and clean up](https://saferm.app/docs/recovery) first.

## Command line

Agents use the CLI, and you can too. It runs the same operations on the same history as the app:

```sh
saferm list                     # the action list; pending actions are shown first
saferm list --status pending    # requests waiting for your decision
saferm view <id>                # one action's details
saferm dispose <id> approve     # or: saferm dispose <id> deny
saferm restore <id>             # put an item back
```

<details>
<summary><b>All commands</b></summary>

<br>

| Command | Purpose |
| --- | --- |
| [`delete`](https://saferm.app/docs/cli#delete) | Move an item into recoverable trash. |
| [`move`](https://saferm.app/docs/cli#move) | Move an item to a recorded destination. |
| [`list`](https://saferm.app/docs/cli#list) | List action history. |
| [`view`](https://saferm.app/docs/cli#view) | Show one action's details. |
| [`dispose`](https://saferm.app/docs/cli#dispose) | Approve or deny a pending action. |
| [`restore`](https://saferm.app/docs/cli#restore) | Return an item to its original path. |
| [`purge`](https://saferm.app/docs/cli#purge) | Permanently erase one or more deleted items. |
| [`cleanup`](https://saferm.app/docs/cli#cleanup) | Remove eligible history records. |
| [`config`](https://saferm.app/docs/cli#config) | Display, create, or reset configuration. |
| [`version`](https://saferm.app/docs/cli#version) | Print the SafeRM version. |
| [`help`](https://saferm.app/docs/cli#help) | Show general or command-specific help. |

</details>

A command exits with status 0 only when it did what you asked. A request that is recorded as pending exits with status 1. See [Exit status](https://saferm.app/docs/cli#exit-status) and [Configuration](https://saferm.app/docs/configuration).

## Documentation

| Start | Use | Reference |
| --- | --- | --- |
| [Overview](https://saferm.app/docs) | [Review requests](https://saferm.app/docs/review) | [How deletes and moves work](https://saferm.app/docs/file-operations) |
| [Quickstart](https://saferm.app/docs/quickstart) | [Review rules](https://saferm.app/docs/review-rules) | [Replacing an existing item](https://saferm.app/docs/replacements) |
| [Install SafeRM](https://saferm.app/docs/installation) | [Restore and clean up](https://saferm.app/docs/recovery) | [Configuration](https://saferm.app/docs/configuration) |
| [Agent setup](https://saferm.app/docs/agents) | [Desktop app](https://saferm.app/docs/desktop) | [Command line](https://saferm.app/docs/cli) |
| | [Notifications](https://saferm.app/docs/notifications) | [CLI output and JSON](https://saferm.app/docs/cli-output) |
| | [Troubleshooting](https://saferm.app/docs/troubleshooting) | |

Revised 2026-12-06
