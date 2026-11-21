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
