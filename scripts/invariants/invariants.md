# SafeRM invariants

## All commands

- Operational commands return plain text by default and JSON with `-j` or `--json`, including failures. Help remains text. JSON result output contains no plain-text prompts.
- With `--json`, a `delete`, `move`, `dispose`, or `restore` prints the whole result, an object whose `actions` list holds every action, even when it holds one. A warning is an entry in that result's `problems` list. `view` prints one action object, and `list` prints a list of actions.
- Flags work before, between, and after positional arguments. `-j` and `--json` are equivalent for every operational command and follow its command name. Flags are registered only on commands they affect and listed in those commands' help pages.
- Missing required inputs, invalid IDs or filters, extra arguments, and conflicting configuration flags fail through the shared internal API before operational file changes.
- Domain validation and operations run through internal APIs. The CLI only selects operations, translates arguments, handles terminal interaction, and exits.
- Every user-facing message comes from a template or TOML/JSON catalog. Tests resolve presentation expectations from those same sources.
- Paths are resolved before storage. Home and path handling support macOS, Linux, and Windows.
- Ordinary delete and move operations create history after execution. Requests requiring approval are saved before execution. A failed result write returns recovery information and is distinguished from a failed filesystem operation.
- Ordinary commands inspect only records and files needed for the requested operation. Interrupted or ambiguous operations are reported without guessing their outcome.
- Move and restore replacement refuse before effects when the configured trash directory lies inside the directory being transferred. Existing or absent trash and review requirements do not permit relocating the retained occupant or any intermediate symbolic link used to reach it. Refused replacements leave files, history, and notifications unchanged; unrelated outside trash links still permit replacement.
- A configured trash directory that is a file or leads through one gives way to the built-in trash directory: delete, move replacement, and restore replacement use the built-in trash, and the file in the way keeps its contents. Path resolution rejects an existing file used as a directory parent.
- `saferm` with no command writes the root help page to standard output, the same text that `saferm help` writes, writes nothing to standard error, and exits 0, whatever the history holds. `saferm --help` and `saferm -h` show the same page.
- An unknown command name exits 1, writes `"<name>": no such command` to standard error, and writes nothing to standard output. `-j`, `--json`, and `--limit` given with no command are rejected.
- `saferm version`, `saferm --version`, and `saferm -v` each write the version that the build is stamped with, without a leading `v`, followed by a newline, to standard output, and exit 0. They do so while the configuration file cannot be read, and they create no history database. `saferm version --json` writes the same version as JSON.
- `--version` or `-v` set together with a command exits 1 with the invalid-input error, prints no result, and runs nothing; the configuration file that the command would have replaced stays as it was. With that command's `--help` as well, the command's help page is printed and the exit status is 0.
- A delete or move that is saved pending exits 1 and prints the pending action on standard output. Pending status adds no diagnostic of its own; an earlier confirmation question or a separate warning or error can still appear on standard error. The ID read from the `actions` list of `delete --json` identifies the record for `view` and `dispose` without a second request.
- A completed request, `view` and `list` of a pending action, `dispose <id> deny`, an empty `list`, an empty `cleanup`, and `config --setup` for an existing file each exit 0. A declined or unanswered question, a blocked restore, and a purge that fails for some IDs each exit 1. A declined reset keeps the file.
- A diagnostic shows a path that contains spaces and backslashes exactly as it is, between quotation marks. The `error` text of the JSON diagnostic decodes to the same characters. The diagnostic of a missing file holds the file's path once. The diagnostic of a move whose transfer fails holds the transfer error and the source path once, in text and in JSON, and leaves the source in place.

## Help

- `saferm help`, `saferm -h`, and `saferm --help` show root help without configuration or database access. Every subcommand supports `help <command>`, `-h`, and `--help`. Help navigation accepts nested command names.
- Root and help commands reject `-j` and `--json` and omit them from their help pages. Operational command pages show both aliases in the options list; combining either alias with `-h` or `--help` still returns plain-text help.
- The help page of `move` and of `restore` lists `--force` and `-f`, the help page of `list` lists `--limit`, `--type`, and `--status`; its one line for `--limit` holds exactly the maintained description, and one of the whole numbers in that description is the built-in limit that `config --default` reports; and the root help page lists the `version` command with `--version` and `-v`.

## Configuration

- Without an active file, configuration comes entirely from embedded TOML. An active file replaces the defaults, except for the settings that always have a value. A `trash-path` the file omits, sets blank, or sets to a value that can't be applied (not a string, a file, or a path through a file) is the embedded one: `config` reports it, a delete puts the item there, restore returns the item from there, and move replacement keeps the occupant there. A `retain-period` the file omits or sets to anything but a whole number of 0 or more is the embedded one: `config` reports it, and `cleanup` succeeds and removes a resolved record only once that many days have passed since its resolution. An omitted `require-review` remains unset. Malformed or unreadable files cause errors.
- `config` reports each value from the file that it replaced, as written, in JSON and in the text display. The text display shows the catalog error below that setting, in red when standard output is a terminal and without color codes otherwise; a configuration whose values all apply shows no error.
- `config` displays every recognized setting, explicit unset states, and the selected source beneath a title and separator. Labels and values align in a 60-column display; long values wrap without truncation, and empty settings remain distinct from omitted settings. Only settings needed for an invoked operation must be usable.
- `config --default` outputs the embedded document without reading active configuration or opening SQLite; JSON returns its structured values.
- The built-in configuration lists no review patterns. With no configuration file, no delete or move waits for approval because of a pattern.
- While the list of review patterns holds a malformed pattern, `saferm config` displays the configuration, writes an error that names the pattern, and exits with status 1.
- `config --setup` creates the active file, preserving an existing file with the specified notice. `--setup --reset` asks the specified confirmation before replacement; a submitted empty response approves, but refusal, cancellation, or EOF preserves the file.
- `config --default` shows `list-limit = 20` and `cli-no-notify = false`, and its JSON holds them as `listLimit` and `cliNoNotify`. `config --setup` writes both keys.
- A configuration file without the two keys reports 20 and false and is left as written. A file that sets them applies them: the text list shows that many actions, and pending actions saved by the command line are kept from the notifier.
- A `list-limit` that can't be applied is replaced by 20 and named by `config` as written, while a valid `cli-no-notify` beside it keeps its value. An empty string for either setting is named as `""` in the text and JSON of `config`.
- `config --setup` fails with the configuration read error, and leaves the entry in place, when a directory or a symbolic link that points nowhere is at the configuration path.

## Delete and move

- `delete <path> <reason>` and `move <source> <destination> <reason>` accept files and directories and optional requester and description metadata.
- Creation stores an action and its operation-specific record together. Deletions have a unique trash identity and historical trash directory; moves have a resolved destination.
- A review pattern that matches a folder protects everything inside it, at any depth, and a request on any of those items needs approval.
- A pattern with no `/` before its last character matches an item of that name in any folder. A pattern with one applies from the filesystem root, and a pattern that is `~` or starts with `~/` applies from the home folder.
- A path pattern that is written through a symbolic link protects the real location. SafeRM follows the links in the folder names that the pattern spells out, up to the first name that holds a `*`, `?`, `[`, `{`, or `\`. A folder whose real name contains `[` is protected under exactly that name when a link leads to it.
- A path pattern in which no name holds one of those characters, and which names a symbolic link, protects the link and the item it points to. Any other pattern that matches a link protects the link alone. A pattern that ends in `/` matches a symbolic link that points to a folder.
- Where a folder ignores letter case for a name, matching ignores it for that name. Where it doesn't, case must match.
- On Windows, a pattern that starts with a drive applies only to that drive. Any other path pattern that is measured from the root applies from the root of the drive that holds the item.
- A delete or move of a folder that contains a protected item needs approval. So does the occupying delete created by move replacement or restore replacement. Links inside the folder are not followed. The action records the first pattern in the list that protects the source. When none does, it records the first pattern in the list that protects an item inside the source.
- When no item SafeRM can see is protected and it couldn't read a folder that some pattern could apply inside, the request is pending. The action records the first pattern in the list that could apply inside that folder, and SafeRM writes a warning that names the folder. A folder that no pattern could apply inside is never read, and an empty pattern counts as no pattern.
- While the list holds a malformed pattern, every delete and move is saved as a pending action. Each one also writes an error that names the pattern and exits with status 1.
- An operation cannot move the active history database or a directory containing it, including through a symbolic home path.
- Ordinary unprotected operations execute immediately and record completion or failure. Moves require an existing destination parent and ask before replacing an item at an occupied destination; failed transfers retain a recoverable copy.
- Ordinary requests are created as pending only when they require separate approval; otherwise they are recorded with their completed or failed outcome. A replacing move is saved pending with its blocker before its own transfer.
- Consented move replacement preserves the occupant under its own recorded delete, returns the move before its delete with lower ID and immutable blocker ID, and retains metadata. No or EOF changes nothing.
- Source and occupant review apply independently. A completed delete releases an unprotected move but leaves a protected source pending. Only saved actions still pending send notifications, delete first and move second.
- Two moves to one occupied destination create separate deletes. In either order, approving the first delete puts the original occupant in trash and its move's source at the destination. Approving the other delete is then refused, because the destination no longer holds the item of its request; both of its actions stay pending and can be denied.
- Failure to save the move and delete atomically records neither, exposes no assigned IDs, leaves the moving source untouched, and identifies an already-retained occupant by its trash ID and paths with a database-result error.
- Existing database upgrades preserve records, diagnostics, and IDs; repeated or concurrent opens behave identically. Removed blocker history does not change the move's reference or permit ID reuse. Pending-dependent reads release the database connection before decisions.
- An empty destination permits an ordinary move without trash. Overlapping paths change no files or history. A missing moving source leaves its pending request unchanged and deniable after its occupying delete completes.
- A file moved to an existing directory, named with or without a trailing separator, lands inside that directory under its own name, and the action records that path. An item of that name already inside the directory is the only item that the replacement question and the replacement concern. Approval and restore use the recorded path. A file moved to the directory that already holds it, and a directory moved into its own contents, fail and change nothing.
- A move between two paths that name the same file, as two spellings do on a volume that ignores letter case and as two hard links do, fails with the overlap error before any question, with a yes answer as with `--force`, and changes neither the file nor history.
- On a volume that ignores letter case, a folder moved to its own occupied child, with the folder's name spelled in another letter case, fails with the overlap error, with a yes answer as with `--force`. The child keeps its contents, the folder stays, and history is unchanged.
- A yes answer covers the item that the question was about. When a separate copy of the occupant, with the same size and modification time, takes the occupied destination while the question is open, the command exits 1 with the changed-item error and no result, and changes neither that file, the moving file, nor history. The same happens when the occupant is removed while the question is open, whether nothing or an empty folder takes its place: the moving file stays, the folder stays empty, and nothing is recorded. The question written with `--json` holds exactly `prompt`, `path`, and `defaultYes`.
- A move or restore to a free path asks nothing. A move or restore to an occupied path asks once on standard error, with no as the default, before any change. An answer of no, an empty answer, and no answer leave both items and history unchanged, write the cancellation notice, and exit 1. An answer of yes and `--force` both move the occupant to trash under its own recorded delete and then carry out the request.
- After consent, a move to an occupied path gives one of four results. With neither item protected, the occupant is in trash, the source is at the destination, both actions are complete, and the command exits 0. With only the source protected, the occupant is in trash, the source stays, the move is pending, and the command exits 1. With only the occupant protected, both items stay, the move waits for the pending delete, and the command exits 1. With both protected, both items stay, both actions are pending under their own rules, and the command exits 1. The result lists the move before its delete, and the move names the delete as its blocker.
- When the occupant was moved to trash and the request's record could not be saved, the text result shows the occupant's source, its trash item, and its trash directory.

## List, view, and dispose

- `list` returns the recorded actions, filtered by type and status when requested.
- `view <id>` returns all recorded action information, including metadata, review rule, destination or trash identity and historical root, decision, and failure.
- `dispose <id> approve` executes an unresolved pending operation after rechecking its source and destination. `dispose <id> deny` leaves files untouched. A resolved action cannot execute twice.
- Approving or denying a blocked move first asks about both actions and the occupying path. Explicit approval permits both named actions even with source review; denial closes both. No or EOF changes neither record nor file.
- Direct blocker denial or transfer failure denies dependent moves with decision, resolution time, and an appended diagnostic identifying the blocker. Preliminary refusal leaves both pending and deniable.
- The text list is a line of column headings followed by one line for each action. Under the headings, an action's line holds its ID, its request time in local time as `DD Mon YYYY HH:mm`, `D` for a delete or `M` for a move, its status, its requester, its reason, and its paths, and each value begins in the terminal column where its heading begins, also after a value of wide characters. A delete shows its source, and a move shows its source, an arrow, and its destination. An action with no requester shows the unset marker. A terminal and a pipe receive the same lines.
- The paths of an action take at most 80 terminal columns. A path that is too long loses folders from its middle, where an ellipsis stands: it keeps its leading folder and its last folders while there is room, then its leading folder or its parent alone, then only its name. A name that is too long by itself keeps its beginning and its end around the ellipsis. The two paths of a move share the 80 columns with their arrow: a move that fits is shown whole, otherwise the longer of the two paths is shortened first, and no name is cut while the two names fit. A control character in a path, such as a line break or a tab, is shown as its backslash escape, so the action stays on one line.
- A reason or a requester takes at most 40 terminal columns. One that is longer is cut and ends with the ellipsis. Each run of whitespace in it is one space, so a reason that holds a line break stays on the line of its action.
- The text list shows pending actions that match the filters first, and then the most recent of the other matches, each group oldest first, so that the newest of them is on the last line. The limit bounds the two groups together: the list never shows more actions than its limit. Pending actions fill the limit first, and when they alone exceed it, the list shows the most recent of them and no other action. When the list leaves matches out, the count line follows the last action directly. This order is the text list's alone: `list --json` keeps the order of its own entry.
- `list` counts every action that matches both `--type` and `--status`. The text list shows at most 20 by default, the configured `list-limit` when the configuration sets one, and the count given by `--limit` when the command line gives one. `--limit 0` and `list-limit = 0` show every match. When the list leaves matches out, it ends with `Showing most recent <shown> of <matches> (Use --limit to change.)`; otherwise it has no such line.
- `list --json` prints one array. With no `--limit` and with `--limit 0` the array holds every match, oldest first, whatever `list-limit` is. With a positive `--limit` it holds the most recent matches, newest first. No match prints `[]`.
- `--limit` reads its value as a decimal number, so `010` is ten. A value that is not a decimal whole number of 0 or more, or that is empty or missing, exits 1 with a diagnostic and no result. The diagnostic is JSON when `--json` or `-j` was read: before a value that is no whole number, and before or after a negative value. When the option follows a value that is no whole number, the diagnostic is text.
- Approval applies to the unchanged item of the request. Approving a pending delete whose file was edited after the request exits 1 with the changed-item error and the file's path, in text and in JSON; the action stays pending, the file keeps its contents, and nothing enters trash. A pending delete whose file did not change is approved and carried out, and the refused one can still be denied.
- A move that waits only for the delete of a protected occupant is bound to its source as well. When a separate copy of the source, with the same size and modification time, takes the source's path, approving the delete exits 1 with the changed-item error: the result holds the completed delete and the pending move, the occupant is in trash, and the copy stays at the source. Approving the move itself is refused in the same way.
- An upgrade invalidates no pending request. A pending request whose record holds no observation of its source is approved after the usual recheck of its source and destination, as its request was recorded.
- Approving the occupying delete runs a waiting move whose source is unprotected and leaves a protected move pending. Denying the occupying delete denies the move. An item that newly occupies the destination when the move is approved stays, and the move stays pending.
- A failure that SafeRM recorded for a path with a backslash is stored with the path escaped and is shown by `view` with the path's own characters, in text and in the decoded `failure` field of its JSON.

## Restore

- `restore <id>` reverses a deletion using only the currently configured trash directory, or a move using its recorded destination. Relocating the trash directory does not require rewriting history.
- An occupied original path is preserved unless its replacement is confirmed. `--force` skips the confirmation.
- Confirmed restore first records a recoverable delete of the occupant, preserving files, directories, and symbolic links. Results put that delete before the restored original. Status becomes restored only after successful restoration.
- No, EOF, or an unfinished confirmation answer changes no files or actions.
- An occupant requiring review creates a pending delete and an identifiable error even with force. The original remains unchanged and unclaimed; approving the delete permits a separate ordinary restore.
- Recording or transfer failures retain recovery locations and partial results. A completed occupying delete remains recoverable if the original claim, transfer, or final recording fails; failures before its claim leave the original unchanged.
- A restore to an occupied path moves an unprotected occupant to trash and lists that delete before the restored action. A protected occupant stays: the restore exits 1, prints the pending delete, and names its ID and rule on standard error. The original stays restorable. Approving the delete frees the path and restores nothing by itself; denying it leaves the path occupied. A failed action whose source is occupied is refused, with `--force` as without it.
- Restoring a pending action fails with the pending-action guidance, which names the action's ID and says to decide the action with `saferm dispose` and then restore again. Restoring an ID that history does not hold fails with the missing-action cause and without that guidance.

## Purge

- `purge <id>...` permanently removes selected deleted items from the current trash directory and marks only successful removals purged. Move destinations cannot be purged.
- Missing items and failed removals are reported accurately. Purged records remain available for the configured history retention period.
- A purge that fails for some IDs prints the purged actions and one problem for each failed ID.

## Cleanup

- `cleanup` removes eligible actions and their operation-specific records transactionally, without removing filesystem contents.
- Removing a record never frees its ID: every later action receives an ID greater than every ID issued before it.
- Retention runs from restoration, purge, denial, or failure, or from completion for completed moves. Restoring a move restarts retention.
- Pending review requests and records needed to recover retained files are preserved regardless of age.
- `cleanup --orphans` additionally removes records whose status-specific expected items are missing. Permission errors do not establish absence. Restored and purged records are not orphans merely because their prior trash item is absent.
- Ambiguous interruptions are reported and retained. Maintenance uses the current trash directory and never searches historical trash directories or the filesystem for manually moved items.
- `cleanup` examines every eligible record, however small `list-limit` is.

## Desktop interface

- The desktop interface executes the same shared operations as the CLI, using the same configuration, history, review rules, and recovery behavior.
- The operations list places pending actions before other actions across all pages. Each group is newest first. Pages default to 20 operations, with 50 and 100 also available; type and status filters use the existing shared API.
- Pending requests can be approved or denied directly from the list. In-progress actions cannot be submitted for another operation through the interface.
- Details expose review rules, blockers, descriptions, decisions, resolution times, and errors in the list, beside the record's own row.
- Restore replacement and configuration reset retain the backend confirmation prompt and path. The interface resubmits with consent only after the user confirms; canceling preserves the files.
- Partial failures retain successful action results and individual diagnostics. A partial purge closes its dialog and refreshes history; a subsequent purge excludes items already purged.
- Cleanup exposes the orphan option. Configuration exposes current values, embedded defaults, setup, and reset. A setting whose value from the file was replaced shows an error naming that value until a save writes the values in effect. Help describes the available operations.
- Older history responses cannot overwrite newer requests. Refresh failures remain visible. Empty and out-of-range pages stay usable without panics.
- The settings that the desktop service saves are the settings that `saferm config` reports, and a save of one setting leaves the others as they were. The page size of the operations list does not depend on `list-limit`.
- Standard action success produces no floating popup. Operation failures use SafeRM's own message dialog.
- Confirmation displays supplied IDs and literal paths without a terminal hint, and only Yes resubmits with consent. Details expose both pending causes; linked decisions and partial errors refresh history. The adapter preserves actions, confirmation metadata, and errors together.

### History list

- Each row of the history list shows its record's ID, status, source, destination for a move, reason, and requester. A record without a requester shows none. A move between two folders that hold the same name shows both ends with their folders.
- The list discloses a record's review rule, blocker ID, recorded failure, description, decision, last operation, the time of its resolution, and the notice of an operation that is in progress or was interrupted. It shows only the ones that the record has, for one record at a time.
- A row offers Approve and Deny for a pending record and Restore for a completed or failed one, and the row of a completed or failed delete can be checked for permanent deletion. Permanent deletion of the checked records asks its confirmation first.
- After an approval or a denial succeeds, the row's disclosed review closes, no question stays open, and the list shows the new status. A decision that fails shows its error. A question that is canceled sends no confirmed request and leaves the record pending with its controls.

### History list layout

The entries of this section and of the two after it hold at the starting window size of 1220 by 820 and at the minimum of 780 by 580, in the light and the dark color scheme, unless an entry names one of them.

- The Operations page begins with the list's filters at the top of its pane.
- A row of the history list begins with its record's ID, in a narrow column of its own before the request date. The ID is printed as its number alone, level with the date. It has a contrast of at least 4.5 to 1 in light and dark mode, also on a row under the pointer, with keyboard focus, or with its details open. The column has a programmatic name.
- The request date has a cell of its own. The local date is on one line and the time is on the line below it, in a smaller size. Neither wraps, and the two are not joined by a word.
- The dates of all rows begin at the same horizontal position, whether or not a row has a checkbox. The checkbox comes after the date.
- A row names its record's type once, through an icon that has the type as its accessible name and its tooltip. A delete and a move have different icons.
- A row prints each path once, with the name of the file or folder in a heavier weight than its directories. A path is drawn with every space that it has, in the row, in the tooltip that shows it whole, and in a question, so that two names that differ only in their spaces look different.
- A path that fits its space is printed whole. A longer path is printed as an ellipsis followed by the longest run of its last directories that fits, and never without its entire parent and its entire name. A path directly under a root is printed with that root.
- When the parent and the name alone are wider than the space, they wrap onto further lines. No part of them is cut off or replaced by an ellipsis.
- A path that is not printed whole can be reached with the keyboard. Keyboard focus on it, and the pointer over it, show the whole path.
- A move prints its source before its destination with an arrow between them. The two are on one line when they fit and the destination is under the source when they do not. When the two ends are on different drives or shares, the shortened ends keep their drive or share, and their folders are shortened like those of any other path. When the two ends are on one drive or share and their parents and names match, the shortened ends keep the nearest folder in which they differ and every name after it, however narrow the space is. When the parents or the names differ, no further folder has to stay.
- The requester is in a column of its own under a visible heading, and the cell of a record without a requester is empty. The reason is under the paths.
- The visible column headings are those of the request date, the requester, and the status, and each begins at the same horizontal position as its values. Every column, including the ones without a visible heading, has a programmatic name.
- A row shows its status once, as one chip.
- A record that has a review rule, a blocker, a description, recorded errors, a decision, a last operation, a resolution time, or an operation in progress has a details control. A record that has none of these has no details control.
- Disclosed details are in a row of their own directly under the record's row. They begin at the horizontal position of the record's paths and extend to the right edge of the list, and a long diagnostic wraps inside them without widening the list.
- Disclosed details show the recorded trash directory and trash item ID of a delete while an operation on it is in progress or was interrupted, and not otherwise.
- The list does not scroll sideways, and the window never scrolls as a whole: only the rows scroll, inside the list. Every cell and control of a row is inside the list's width, and no control overlaps text.

### Controls and keyboard

- The sidebar has one control that starts a new operation, named New operation, under the logo and above the navigation. The wide sidebar prints the name beside a plus and shows no tooltip for it. The collapsed sidebar draws the plus alone and shows the name in a tooltip, under the pointer and on keyboard focus. The plus has a contrast of at least 3 to 1 against its mark in light and dark mode.
- Every control of the sidebar has one layout, when the sidebar is wide and when it is collapsed, with the control for a new operation closed or open: the controls are of one height, and their symbols are at one horizontal position.
- Activating the control opens it in place. Two commands, Delete… and Move…, appear in that order in rows directly beneath it, and the navigation stays below them and uncovered. The wide sidebar prints each command's name, and the collapsed sidebar shows it in a tooltip. Until the control is opened, the sidebar offers no delete command and no move command.
- Choosing a command closes the group and opens the blank form of that type. Activating the control again closes the group. Escape closes the group, opens no form, and returns keyboard focus to the control.
- The open group of New operation closes when a gesture of the pointer outside it ends, whether a click, a press of another button, or a scroll by touch, and when keyboard focus leaves it. None of these starts an operation. A click on a control outside the group still acts on that control, also when closing the group moves the control.
- The keyboard alone opens the control, moves to its commands, and chooses one. A form that is canceled, by Escape or by its Cancel control, returns keyboard focus to the control for a new operation.
- The control cannot be used while an operation is being carried out.
- In the collapsed sidebar, each of the controls for the list, history cleanup, help, the color scheme, and settings shows its name in a tooltip, under the pointer and on keyboard focus.
- With rows checked, starting a delete from the sidebar opens a blank delete form, and the rows stay checked.
- A pending row offers Approve, then Deny, then the details control when the record has one. An eligible row offers Restore. Each is an icon button whose tooltip is its accessible name, shown on pointer and on keyboard focus. A control that was activated does not leave its tooltip over the dialog that it opened. The two controls that turn the page are named Previous page and Next page, with the same tooltips. No button of the list, of a form, or of a dialog is without an accessible name.
- The row controls are all of one size, at least 24 by 24 CSS pixels, and the last control of every row ends at the same horizontal position.
- The control that permanently deletes the checked records carries their count and appears in the list's toolbar, above the rows, while at least one row is checked. Its label with the count is whole at every window width from the minimum to the starting width. The sidebar holds no control for permanent deletion.
- The control that marks a row for permanent deletion is a checkbox, and its checked state is exposed and drawn differently from its unchecked state.
- Every control that the keyboard reaches shows a focus indicator at least 2 CSS pixels thick whose color has a contrast of at least 3 to 1 against the surface behind it. A question or a notice shows that indicator on the button that holds focus from the moment it opens, and keeps showing it when Tab or Shift+Tab carries focus past its last or first control. A control that takes focus is in view and uncovered, whether Tab or Shift+Tab brought focus to it: the list scrolls it clear of its headings.

### Layout of forms and messages

- Each creation form has a programmatic name. Each of its fields has a programmatic label that stays when the field is filled, and a placeholder.
- Every control of a creation form has an accessible name, and the submit control's tooltip is that name. One control closes the form without submitting, and it sits in the form's top right corner.
- In the move form the source field is above the destination field, and a mark between them that points from the source to the destination stays visible when both are filled.
- The error of a picker that failed is shown with the field that the picker belongs to, and is that field's accessible description. The other fields are not marked.
- A creation form and every message fit inside the window at the minimum size.
- A question prints its path once, in an element of its own that holds the whole path and nothing else. A path of any length wraps inside the question.
- Every dialog follows the color scheme: its surface and its text change with the scheme, and the text keeps a contrast of at least 4.5 to 1 against the surface.
- The app carries the copyright notice and the license of the typeface that it bundles.

### Path forms

- The forms of a path run from the whole path to the ellipsis with the parent and the name, each shorter than the one before. Every form holds the entire parent and the entire name.
- A path directly under a Unix root, a drive, or a share, and a path whose parent is directly under one, has the whole path as its only form.
- On a Unix path only the forward slash separates names. On a Windows path the backslash and the forward slash both do.
- On request the shorter forms keep the drive or the share and put the ellipsis after it.
- On request every form keeps more of the last names than the parent and the name. The names that two paths share at their ends are counted back from the last name to the first pair that differs.

### Record named by a launch

- `saferm-app --review <id>` shows the history section, on the page that holds the record, with the record's row scrolled into view and holding keyboard focus. This holds for a first launch and for a launch that is handed to the running app, also while Settings is open.
- A filter that excludes the named record is cleared, and a filter that includes it is kept. The record's page is its page under pending-first ordering with the kept filters.
- Of two launches in a row, the row of the later one holds focus, also when the hand-over or the lookup of the earlier one finishes last. A launch whose hand-over is empty displaces nothing.
- The named row offers the controls of the record's current status, also when the row was already on the page. A record that was completed since its notification offers Restore and no decision.
- A launch that names a record closes the SafeRM dialog that is open, including the question of another record, a form that was not submitted, and a reported failure, and sends no request. A launch that names nothing leaves the dialog as it is.
- When a launch names a record while a request is still running, the question of that request is not asked afterwards and takes no focus. Its error and its partial result are still shown in one message, and closing that message returns to the question that the launch brought, which can still be answered.
- A launch that names nothing does not erase a named launch that the frontend has yet to take. A later named launch replaces an earlier one.
- A launch that names a record that history does not hold shows one message that names the ID. The list, its filters, and its page stay as they were.
- A refresh of the list leaves keyboard focus on the named row while the row is on the page.

### Request forms

- A delete and a move are each started from the sidebar and each open their own blank form, whatever rows are checked. The delete form needs a source and a reason. The move form needs a source, a destination, and a reason. A form that lacks one of them cannot be submitted.
- A request made in a form is recorded with the requester `GUI`, the reason and paths that were entered, the type of its form, and no description.
- Closing a form without submitting records nothing and leaves the checked rows checked. A form sends its request once, also when its submit control is activated twice.
- Each path field accepts typed text and offers a file picker and a folder picker. A chosen path fills the field. A picker that is canceled leaves the field's text as it was.
- A move to an occupied destination, typed or picked, asks one SafeRM question after submission. A file moved to an existing folder is recorded at its own name inside that folder.
- Packaged app: Each form's pickers choose a regular file and a folder on macOS, Windows, and Linux, and choosing a destination creates nothing.

### One dialog for each request

- At most one SafeRM dialog is open at any time. A form closes before the question, notice, or message that follows its request.
- A restore to a free path completes with no further dialog, and the list shows the record restored.
- A restore to an occupied path replaces the form with one question that names the path once. Declining sends no further request. Confirming sends the request once, with the item that the question was about.
- A confirmed restore whose occupant is protected shows one notice that names the pending delete's ID and rule and says to approve or deny it. SafeRM Notify receives nothing for that pending delete, and still receives the ID of a pending action that another desktop request saves.
- A restore that cannot start, and a request that fails, show one message with the cause. A failure that follows the occupant's delete shows the failure together with that recorded delete.
- A request that returns an error together with saved actions, as a delete does while a review rule is malformed, shows the error and the saved actions together.
- A failure that left an action out of history, as a restore does when the delete of its occupant cannot be recorded, shows the error with that action's source path, trash item ID, and trash directory, and shows no ID for it. The occupant's contents are in that trash item. A move that was carried out but could not be recorded shows its source path and its destination, where the item is.
- A failure of the service in Settings or Help, such as a settings save or a documentation address that cannot be opened, shows one message. A settings save that fails after Settings was left is still shown. While such a message is shown, an open form is out of view, and closing the message returns to the form with its entries.
- A question's confirm control sends one confirmed request, also when it is activated twice.

### Settings

- Settings shows the list limit and the CLI notification preference in effect. A configuration file that has neither key shows 20 and off.
- Changing either one saves that setting, including 0 and off, and leaves every other setting as it was. A list limit that is not a whole number of 0 or more is not saved, and its field is marked once focus leaves it.
- Changes to both that follow each other quickly are saved, also when Settings is left before the save delay ends.
- A value in the file that can't be applied for either setting shows the invalid-value error under its field until a save writes the values in effect.
- After the list limit and the notification setting are saved in Settings, `saferm config` reports the saved values, and Settings shows them when it is opened again.

### Version, About, and menus

- The desktop service reports the version that `saferm version` prints for the same build, and the Help page shows it.
- The text of About SafeRM holds that version once. The About item of the macOS menu bar runs the application's own handler, which shows that text, and not the system's panel, which shows the bundle's version keys.
- Learn More on the Help page, and Help → Learn More in the macOS menu bar, hand `https://saferm.app/docs` to the system's URL opener. The Help page stays as it was. A menu command that cannot open the address logs the error and sends it to the frontend, which shows it in one message.
- The macOS menu bar holds Close, the Window menu's Minimize, the Edit commands Undo, Redo, Cut, Copy, Paste, Delete, Select All, and speech, and the View commands for zoom and full screen.
- Packaged app: Help → Learn More leaves the SafeRM window, an open form, and the form's values as they were. File → Close, the Window menu, and each Edit and View command work on macOS. About SafeRM shows the version of `saferm version` once.

## Desktop notifications and installation

- The packaged GUI includes SafeRM Notify, an optional notifier that runs independently of the GUI. CLI-only installations perform no registration. Disabling SafeRM Notify leaves CLI and GUI operations, including manual decisions, available.
- Creating a pending request sends one local message after history is committed. Notifications use this push; there are no history scans, reminders, or repeated checks.
- Notifications show operation type, filename, and optional requester. Approve and Deny use the shared decision logic. Review opens the requested operation's row, launching or focusing the GUI as needed.
- First launch of the packaged GUI registers SafeRM Notify for the user. Development launches perform no registration. Subsequent launches preserve the user's decision to disable startup.
- macOS bundles contain SafeRM Notify as an embedded login item. Windows and Linux packages install both programs. Windows upgrades restart SafeRM Notify only when it was running before the upgrade; uninstall waits for its shutdown before removing its files and startup registration.
- With `cli-no-notify` false, a listening notifier receives the ID of every pending action that a delete, a replacing move, and a restore save. With `cli-no-notify = true` it receives none of them, also when the request names a requester. The saved actions, their statuses and rules, and the files are the same in both cases.

### Notification decisions

- A notification's Approve or Deny on a record that needs no question carries out the decision and opens nothing.
- A notification's Approve or Deny on a move whose blocker is pending changes neither record nor file and opens SafeRM with the move's ID and the decision. SafeRM then shows one question. Yes carries out the decision on both records once. No, and closing the question, leave both pending.
- A notification decision that fails is logged and opens SafeRM with the record's ID, the diagnostic, and the IDs of the actions in the partial result. SafeRM shows one message with them and sends no request, also when history no longer holds the record or cannot be read; the message then also says why the record is not shown.
- A notification decision whose error joins another cause to the wait for its question is a failed decision: it is logged and asks nothing.
- SafeRM asks the question of a notification's linked decision only while the move and the delete that it waits for are both still pending. When either was decided since, it shows the row with its current controls and asks nothing. When the move cannot be looked up, or either record cannot be read, one message names the record that could not be read, gives the cause, and says that the decision on the move was not carried out; nothing is asked.
- SafeRM Notify, run from its installed place, starts the GUI beside it with the record's ID alone for Review, with the decision and its question for a linked decision, and with the diagnostic and the partial result for a failed decision.
- A notification's Review, and a click on the notification, open the record's row and decide nothing.
- Packaged app: The three cases above hold with SafeRM open and with SafeRM closed, and no native error alert appears.

## Release packages and download installers

- Permanent: stable `vMAJOR.MINOR.PATCH` tags supply package versions. Malformed tags and components outside Windows' 16-bit version range are rejected before release assembly.
- Permanent: assembly produces both architectures' macOS, Windows, DEB, and RPM packages, both installer scripts, and matching SHA-256 checksums. A signed release requires every signed macOS and Windows input; an absent signed input fails before any release directory is created.
- Permanent: Test/Package retains each final package as an individually downloadable file under its release filename. Each native installer test downloads its own package. The tag release verifies all eight packages and both installer scripts against the checksums from assembly before publishing.
- Permanent: the Unix and PowerShell scripts select the native platform and architecture and install the complete GUI, CLI, and SafeRM Notify from actual release packages. Latest selection, explicit versions with or without `v`, and reinstallation leave a working CLI and matching package metadata.
- Permanent: installation and reinstallation preserve existing SafeRM data. An optional previous-release input exercises an upgrade between real package versions. Bad checksums, unavailable downloads, and malformed requested versions fail without changing installed executables.
- Permanent: macOS bundles retain valid signatures and a CLI link. Linux package installation resolves runtime dependencies and exposes the CLI at `/usr/bin/saferm`; a private invoking home or temporary-directory preference does not cause APT's unsandboxed-download warning.
- Permanent: the Unix installer accepts a PATH entry that reaches the installed CLI through a directory symlink. It warns when PATH selects a different executable.
- Permanent: Windows installs in a directory containing spaces, adds that directory exactly once to user PATH, and exposes the CLI in the invoking PowerShell session. Uninstall removes the programs and the PATH directory while preserving SafeRM data.
- Permanent: preparing application bundles and binary archives for signing creates no DMG, NSIS installer, DEB, or RPM. Packaging later uses those compiled binaries without rebuilding them.
- Permanent: application tests can run without producing or signing distribution packages. Installer tests use newly built packages and include DMG/NSIS installation; enabling installer tests also enables their required packaging.
- Permanent: distribution signing applies to the executables, application bundles, and final macOS/Windows packages. Signed builds produce no separate unsigned installers. Unsigned binary archives are retained only by explicit selection during signed builds; temporary transfers and assembly inputs are deleted after successful assembly. If assembly fails or cleanup cannot finish, those inputs remain available for up to one day so failed jobs can be retried.
- Permanent: Test/Package owns application tests, packaging, signing, and installer tests. Release calls it with all required checks, then publishes its resulting files without rebuilding or duplicating them.

Desktop interface checks run through `wails3 task test:desktop` on macOS and Linux. An entry that begins "Packaged app" needs the native window, pickers, menus, or notifications, so it is checked by running the packaged app and recording the platform, the build's version, and the result. That task builds the server-mode app and the CLI outside the checkout, installs the Python package `playwright` in the version of `scripts/requirements.txt` into a virtual environment outside the checkout, has it install Chromium into Playwright's per-user browser cache, and runs `scripts/desktop-checks.py`. It needs Python 3.11 or newer as `python3`. Release assembly isolation checks run through `python3 -B -m unittest discover -s scripts -p release_test.py -v`. Packaging stage checks run through `python3 -B scripts/package-checks.py /absolute/binary/directory /absolute/new/package/directory` with real native executables. Native installer checks run through `python3 -B scripts/install/test-install.py /absolute/release/directory VERSION /absolute/new/test/directory` and Test/Package. Linux and Windows installation checks require disposable runners. Workflow syntax and expressions are checked with actionlint; runner scheduling and artifact cleanup require a GitHub run.
