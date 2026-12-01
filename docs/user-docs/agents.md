# Agent setup

SafeRM protects only the deletes and moves that your agent makes through `saferm`. It doesn't intercept `rm`, `mv`, or any other command. Tell the agent to use `saferm delete` and `saferm move`, and block the direct commands where your agent harness allows it.

## Add SafeRM to your agent's instructions

Add this to your agent's instruction file, such as `AGENTS.md` or `CLAUDE.md`:

```markdown
Use `saferm` for file deletes and moves. It keeps them recoverable.

- Delete: `saferm delete "<path>" "<reason>"`
- Move: `saferm move "<source>" "<destination>" "<reason>"`
- The reason should say why the change is needed.
- A `pending` result exits with status 1 and means the path needs the user's approval. The request is already recorded: report the action ID to the user, and don't run it again.
- Use `saferm help` for full usage instructions.
```

## Optional command options

Add any of these options to the instruction when you want your agent to use it.

| Option | Use |
| --- | --- |
| `--requester "<name>"` | Record which agent made the request. SafeRM shows the name with the action but doesn't verify it. |
| `--description "<text>"` | Record more context for the request. |
| `-j`, `--json` | Write results and errors as JSON. See [CLI output and JSON](cli-output.md). |

## What the agent gets back

Each command prints the ID and status of every action that it created or changed. It exits with status 0 only when it did what was asked. A pending request, a declined question, and a failure all exit with status 1, and the output tells them apart.

- A `completed` delete or move has already happened. You can restore it later.
- A `pending` action leaves its item in place until you approve or deny it. Its command exits with status 1 and still prints the pending action. The agent should read the output, report the ID to you, and not send the request again. See [Review requests](review.md).
- A result can hold more than one action. A move onto an existing item returns two actions: the move, and the delete of that item. The delete can already be complete while the move is pending. The agent should read the status of every action in the result before it says which files changed. See [Replacing an existing item](replacements.md).
- A move or restore onto an existing item asks for confirmation on standard input. If the agent's command receives no input, the question counts as declined: nothing changes, and the command exits with status 1. `--force` skips the question.

[In scripts](cli-output.md#in-scripts) describes how to read a result as JSON.

## Block direct `rm` and `mv`

To stop your agent from running destructive commands directly, set its harness permissions:

- [Claude Code permissions](https://code.claude.com/docs/en/permissions)
- [Codex permissions](https://learn.chatgpt.com/docs/permissions)

For another harness, see its documentation on command permissions.

Revised 2026-11-29
