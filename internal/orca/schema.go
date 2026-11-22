package orca

// Use is one Orca command that this package calls, with the flags that it passes.
type Use struct {
	Command string
	Flags   []string
}

// Uses lists every Orca command and flag that this package uses. A function that calls a new command or passes
// a new flag adds it here, so that Compare can tell when an update of Orca took it away.
var Uses = []Use{
	{Command: "status", Flags: []string{"json"}},
	{Command: "agent-context", Flags: []string{"json"}},
	// The batch commands: the repositories that Orca tracks, the worktrees that hold a review, and the terminals
	// in them.
	{Command: "repo list", Flags: []string{"json"}},
	{Command: "repo show", Flags: []string{"repo", "json"}},
	{Command: "worktree ps", Flags: []string{"limit", "json"}},
	{Command: "worktree list", Flags: []string{"repo", "json"}},
	{Command: "worktree current", Flags: []string{"json"}},
	{Command: "worktree create", Flags: []string{"repo", "name", "base-branch", "parent-worktree", "setup", "json"}},
	{Command: "worktree set", Flags: []string{"worktree", "display-name", "workspace-status", "comment", "parent-worktree", "json"}},
	{Command: "worktree rm", Flags: []string{"worktree", "force", "json"}},
	{Command: "terminal list", Flags: []string{"worktree", "json"}},
	{Command: "terminal create", Flags: []string{"worktree", "title", "command", "json"}},
	{Command: "terminal show", Flags: []string{"terminal", "json"}},
	{Command: "terminal read", Flags: []string{"terminal", "screen", "json"}},
	{Command: "terminal send", Flags: []string{"terminal", "text", "enter", "json"}},
	{Command: "terminal close", Flags: []string{"terminal", "tab", "json"}},
	// The bot commands: the bots of this machine, the project that the reviews nest under, and a bot's
	// automations with their runs.
	{Command: "bot list", Flags: []string{"json"}},
	{Command: "repo add", Flags: []string{"path", "json"}},
	{Command: "automations list", Flags: []string{"json"}},
	{Command: "automations create", Flags: []string{"bot", "name", "prompt", "trigger", "precheck", "precheck-timeout", "disabled", "json"}},
	{Command: "automations edit", Flags: []string{"id", "prompt", "precheck", "precheck-timeout", "json"}},
	{Command: "automations runs", Flags: []string{"id", "limit", "json"}},
	// gadfly never calls this one: the steps that `gadfly bot print sweep` prints tell the bot to. It is
	// here so that `gadfly doctor` can tell when Orca took the command or one of these flags away.
	{Command: "orchestration worker-start", Flags: []string{"worktree", "agent", "task-title", "spec"}},
}

// Compare returns each entry of Uses that the schema no longer has: a command by its name, and a flag as the
// command's name followed by the flag. The schema lists no output fields, so a field that went away is found
// when an answer is parsed.
func Compare(s Schema) []string {
	flags := make(map[string]map[string]bool, len(s.Commands))
	for _, c := range s.Commands {
		set := make(map[string]bool, len(c.Flags))
		for _, f := range c.Flags {
			set[f] = true
		}
		flags[c.Command] = set
	}
	var gone []string
	for _, u := range Uses {
		have, ok := flags[u.Command]
		if !ok {
			gone = append(gone, "orca "+u.Command)
			continue
		}
		for _, f := range u.Flags {
			if !have[f] {
				gone = append(gone, "orca "+u.Command+" --"+f)
			}
		}
	}
	return gone
}
