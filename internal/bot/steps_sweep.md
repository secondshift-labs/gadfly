Run gadfly's review sweep for your owner. Do not review anything yourself, and post nothing on GitHub.

1. Find the workspace of the project `{{project}}`. In `orca repo list --json`, take the projects whose `displayName` is exactly `{{project}}`.
   - With one, its workspace is `id:<its id>::<its path>`.
   - With none, end with one line: "Review sweep: not started, there is no {{project}} project. Run `{{gadfly}} bot setup`."
   - With two or more, end with one line: "Review sweep: not started, more than one {{project}} project (<their paths>)".
2. Start one worker in that workspace, so that each review's worktree nests under it:

   orca orchestration worker-start --worktree "<workspace>" --agent claude --task-title "Review sweep" --spec "<spec>"

   The spec: "Run the sweep of the gadfly-review-batch skill, with `sweep --quiet-repeats` as its arguments. Follow the skill as written. The sweep approves its own plan, so launch it without asking. Never ask about a pull request under 'Your pick'. Post nothing on GitHub, publish nothing, and summarize no finding. Skip the skill's last step, which closes the session: Orca closes this worker when it finishes. Report with worker_done: every line that the launch printed, and what the sweep printed apart from 'Your pick'. When the sweep refused because another sweep holds the lock, say that. When the sweep printed nothing, say that."
3. End with NO_REPLY.

When the worker reports, write to your owner:

- One line for each pull request that was launched: "<owner/repo#n>: review running in <worktree path>".
- One line for each pull request that did not start, and for each step that FAILED, with its reason.
- What else the sweep printed that needs your owner: its unread reviews, a review that was launched before and has no agent left, an agent that is held, and a fault that stopped it. The sweep ran with `--quiet-repeats`, so it has left out what it already said today. Report what it printed, and add nothing from an earlier hour.

When another sweep held the lock, or the worker has nothing of the above to report, end with NO_REPLY.
