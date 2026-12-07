# Privacy policy

Last updated: December 5, 2026

SafeRM is published by Shulem Deen. This policy explains what information the SafeRM software and the website at `https://saferm.app` handle.

**SafeRM collects no personal information.** The software has no accounts, no telemetry, and no servers. Everything that it records stays on your computer, and the publisher never receives it.

## What this policy covers

- The SafeRM software on macOS, Windows, and Linux: the `saferm` command, the SafeRM desktop app, and SafeRM Notify, however you installed them.
- The website at `https://saferm.app`.

## Information that SafeRM keeps on your computer

SafeRM makes file deletes and moves recoverable. To do that, it keeps the following in the `.saferm` folder in your home folder:

- **Action history.** For each delete or move that is requested through SafeRM, the history holds the paths involved, the reason given, and the requester's name and a description when the request supplies them. It also holds the item's type, size, modification time, and filesystem identifier, the times and status of the action, your decision, and any error messages.
- **Deleted items.** The files and folders that were deleted through SafeRM are kept whole in a trash directory until you restore them or permanently delete them.
- **Settings.** Your SafeRM settings, which include your review rules.
- **Error log.** Errors from the desktop app and SafeRM Notify are logged, and an error can include a path.

SafeRM uses this information only on your computer: to show you what was deleted or moved and why, to hold requests for your approval, and to restore items. SafeRM does not examine the contents of your files.

When a request waits for your approval, SafeRM Notify can show a notification through your operating system. The notification gives the type of action, the name of the item, and the requester's name if the request gave one.

## Information that the publisher collects

None. The software sends no information to the publisher. The publisher cannot see your files, your paths, or your history, and cannot tell whether you use SafeRM at all.

## Sharing and disclosure

SafeRM shares, sells, and discloses no information, because none of it leaves your computer. The SafeRM programs communicate only with each other, over a connection that is limited to your computer.

## The website

The website has no analytics and no advertising. It is delivered through Cloudflare, which processes the technical data that every web request carries, such as your IP address, to serve and protect the site and to count traffic. For that protection, Cloudflare can run a security check in your browser and set a security cookie. See the [Cloudflare Privacy Policy](https://www.cloudflare.com/privacypolicy/).

## Other companies' services

Some things that you do with SafeRM involve other companies, under their own privacy policies:

- **Downloads.** SafeRM is downloaded from GitHub or from Microsoft, depending on how you install it.
- **Microsoft Edge WebView2, on Windows.** The desktop app displays its window with WebView2, a Microsoft component. SafeRM does not download or install WebView2. The desktop app checks for WebView2 before it opens, and if it isn't installed, it prompts you to install it. If you click OK, your browser opens Microsoft's download link for the WebView2 installer, and you run that installer yourself. If you choose Cancel, nothing is requested from Microsoft. WebView2 sends diagnostic data to Microsoft, and a crash report if it crashes, as the [Microsoft Privacy Statement](https://privacy.microsoft.com/privacystatement) describes. The **Diagnostic data** setting in Windows controls the optional part of that data. SafeRM displays only its own built-in interface in WebView2 and loads no web pages in it.
- **Support.** If you report a problem on GitHub, what you post there is public and is handled by GitHub.

## Security

The `.saferm` folder is in your home folder, where your operating system's file permissions limit it to your user account. An administrator of the computer can also read it, and so can any program that runs under your account. SafeRM does not encrypt the folder. To encrypt it, use your operating system's disk encryption. If you choose a trash directory elsewhere, that folder's permissions apply.

## Your choices

All of this information is on your computer and under your control. In the desktop app or with the `saferm` command, you can view the history, restore or permanently delete items, remove history records, and change your settings. See [Restore and clean up](https://saferm.app/docs/recovery).

Deleting the `.saferm` folder, and your trash directory if you chose another one, removes this information. Uninstalling SafeRM leaves that folder in place, so that a later reinstall finds your history and deleted items.

The publisher holds no information about you, so there is nothing for the publisher to provide, correct, or delete.

## Children

SafeRM is a tool for software developers and is not directed at children. It collects no information from anyone.

## Changes to this policy

When SafeRM's handling of information changes, this policy is updated and its date is revised.

## Contact

For a question about this policy, open an issue at [github.com/shdeen/saferm/issues](https://github.com/shdeen/saferm/issues). Issues are public, so leave private details out of them.
