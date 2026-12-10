package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/doctor"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/skills"
)

// Shell completion. `gadfly completion <shell>` prints a script that cobra writes. Once a shell has loaded
// it, the shell asks this binary what can follow the words that are typed, through cobra's own hidden
// command, `gadfly __complete`. So the script holds no list of commands, and it stays right when gadfly
// gets a new command.
//
// cobra answers for the commands and for the flags. This file answers for the rest: the words and values
// that are one of a fixed few, the names of the skills and of the settings, and the values of the batch
// verbs' flags, whose words cobra does not parse.

// shells are the shells that cobra writes a script for.
var shells = []string{"bash", "zsh", "fish", "powershell"}

const completionNotes = `Load the script when your shell starts. It asks this gadfly what can follow, so it needs no update.
bash: source <(gadfly completion bash), with the bash-completion package installed
bash 3.2, which macOS ships: eval "$(gadfly completion bash)", with the same package
zsh: source <(gadfly completion zsh), after compinit has run
fish: gadfly completion fish | source
powershell: gadfly completion powershell | Out-String | Invoke-Expression`

func newCompletion(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:     "completion <" + strings.Join(shells, "|") + ">",
		Short:   "Print the script that completes gadfly's commands in your shell",
		Long:    completionNotes,
		Example: "gadfly completion zsh\nsource <(gadfly completion zsh)",
		// A shell reads the script each time it starts. A look for a newer release there would read the
		// settings and could call GitHub, once for every new terminal.
		Annotations:       map[string]string{noNotice: "true", noUpdate: "true"},
		ValidArgsFunction: words(shells...),
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 || !slices.Contains(shells, args[0]) {
				return usage("completion takes the name of one shell: " + strings.Join(shells, ", "))
			}
			return nil
		},
		RunE: run(func(cmd *cobra.Command, args []string) error {
			root := cmd.Root()
			switch args[0] {
			case "bash":
				return root.GenBashCompletionV2(deps.Stdout, true)
			case "zsh":
				return root.GenZshCompletion(deps.Stdout)
			case "fish":
				return root.GenFishCompletion(deps.Stdout, true)
			}
			return root.GenPowerShellCompletionWithDesc(deps.Stdout)
		}),
	}
}

// completing reports whether a command is one of the two that cobra adds to answer a shell. Neither is a
// command that a person runs, and a shell calls one at each press of the tab key.
func completing(cmd *cobra.Command) bool {
	return cmd.Name() == cobra.ShellCompRequestCmd || cmd.Name() == cobra.ShellCompNoDescRequestCmd
}

// complete is what a command offers after its own name: the candidates, each as a word, or as a word, a tab
// and what the word means.
type complete = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective)

// starting keeps the candidates that start with what is typed so far. A shell does that too, and cobra does
// it for the commands and the flags, so the answers here are of one kind with those.
func starting(candidates []string, typed string) []string {
	var kept []string
	for _, c := range candidates {
		if strings.HasPrefix(c, typed) {
			kept = append(kept, c)
		}
	}
	return kept
}

// words offers a fixed list for a command's first word, and nothing after it. No file is ever offered.
func words(list ...string) complete {
	return func(_ *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return starting(list, typed), cobra.ShellCompDirectiveNoFileComp
	}
}

// skillNames offers the name of each guide that the binary carries, with its summary.
func skillNames(_ *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	guides, err := skills.All()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(guides))
	for _, g := range guides {
		names = append(names, g.Name+"\t"+g.Summary)
	}
	return starting(names, typed), cobra.ShellCompDirectiveNoFileComp
}

// settingKeys offers each setting's path for a command's first word, with what the setting is. The words
// after the key are its value, which can be a folder, so the shell offers files there.
func settingKeys(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveDefault
	}
	keys := make([]string, 0, len(settings.Keys))
	for _, k := range settings.Keys {
		// set refuses a key that moved to orca-bots, and unset still removes one.
		if k.Moved != "" && cmd.Name() == "set" {
			continue
		}
		keys = append(keys, k.Path+"\t"+k.Help)
	}
	return starting(keys, typed), cobra.ShellCompDirectiveNoFileComp
}

// batchWords answers for the words of a batch verb that are no flag. cobra parses none of a verb's words,
// but it knows the flags that the verb's help lists, and offers their names by itself. What it cannot know
// is which word is a flag's value. So after a flag that takes a value nothing is offered, but for the folder
// of --prompt-dir. plan says that the verb's own word is the path of a plan file.
func batchWords(plan bool) complete {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if strings.HasPrefix(toComplete, "-") {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		if len(args) > 0 && strings.HasPrefix(args[len(args)-1], "--") {
			if last := cmd.Flags().Lookup(strings.TrimPrefix(args[len(args)-1], "--")); last != nil && last.Value.Type() != "bool" {
				if last.Name == flagPromptDir.name {
					return nil, cobra.ShellCompDirectiveFilterDirs
				}
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
		}
		if plan {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

// completes gives every command of the tree an answer for the shell. A command that sets none gets the one
// that offers nothing, where cobra's own would offer the files of the working folder to a command that
// takes no file. The values of the flags that are one of a fixed few are set here too, beside each other.
func completes(root *cobra.Command) {
	fixed := map[string]map[string][]string{
		"gadfly doctor":   {"for": doctor.Targets},
		"gadfly queue":    {"format": queueFormats},
		"gadfly settings": {"format": settingsFormats},
	}
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd.ValidArgsFunction == nil && len(cmd.ValidArgs) == 0 {
			cmd.ValidArgsFunction = cobra.NoFileCompletions
		}
		for flag, values := range fixed[cmd.CommandPath()] {
			_ = cmd.RegisterFlagCompletionFunc(flag, cobra.FixedCompletions(values, cobra.ShellCompDirectiveNoFileComp))
		}
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(root)
}
