# Opening review for the user in a pane

Read this at gadfly-review-pr's Step 10.9, before arming the wait, on a run that waits. `loupe handoff` opens `loupe review` for the user in a split beside this agent's pane, so the user never has to find a terminal and type the command. `loupe handoff --help` is the source for what it does; when this file and the help disagree, the help wins and this file is stale.

## Step

Run `loupe handoff --run "$RUN" --json`, with any `LOUPE_HOME` override the run used. It works only inside a pane host loupe detects, such as Orca: it picks the split direction and starts review in the new pane against the run's own data root.

- `"ok": true` → at the hand-off message, say the review is open in the pane beside this one instead of asking the user to run `loupe review`. Still print both commands, because `loupe publish` is the user's to type and a closed pane is reopened by hand.
- `review-open` → a review of this PR is open already, and loupe opens no second one. When its `details.run` is this run, which is the usual case after Answer mode, the user is in that review and sees the replies there: say so, and arm the wait again. When it names another round, ask the user to finish or quit that review, then hand off again.
- Any other refusal or non-zero exit → the hand-off is the printed commands alone. Say why in one line: `error.message`, or for a loupe old enough to lack `handoff`, that upgrading loupe opens review in a pane. Outside any pane host (`no-pane-host`) that line MAY be dropped. MUST NOT retry it: after `pane-failed` the split may already be open.

Whether the split takes focus depends on the host, and `loupe handoff --help` says which. In Orca it never does: Orca can focus a pane only by switching the user's view to its worktree, so the pane waits in this agent's tab until the user opens it.

## Every round is a new pane

After Answer mode, the next hand-off runs `loupe handoff` again, which opens a new pane unless it refuses `review-open`. MUST NOT look for, reuse or close an earlier review pane: the user may have started review in it again, and anything sent there lands in review as keystrokes.

## What this skill MUST NOT do to the pane

- MUST NOT send keys or text to, read output from, resize, close or reuse a pane running `loupe review`.
- MUST NOT run `orca` itself to open, find or inspect a review pane.
- MUST NOT open `loupe publish` in a pane or by any other route.
