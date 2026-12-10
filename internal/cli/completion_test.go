package cli

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// answers runs the hidden command that a shell calls at a press of the tab key, and returns the words that it
// offers, each without what the word means, and the number of cobra's directive.
func answers(t *testing.T, words ...string) (offered []string, directive string) {
	t.Helper()
	out, _, status := gadfly(t, Deps{}, append([]string{"__complete"}, words...)...)
	if status != 0 {
		t.Fatalf("gadfly __complete %q ended with status %d", words, status)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, ":") {
		t.Fatalf("gadfly __complete %q printed no directive:\n%s", words, out)
	}
	for _, line := range lines[:len(lines)-1] {
		word, _, _ := strings.Cut(line, "\t")
		offered = append(offered, word)
	}
	return offered, strings.TrimPrefix(last, ":")
}

// The numbers of cobra's directives: offer the files of the folder, offer no file, and offer folders only.
const (
	offerFiles   = "0"
	offerNothing = "4"
	offerFolders = "16"
)

func TestCompletionPrintsAScriptForEachShell(t *testing.T) {
	for shell, mark := range map[string]string{
		"bash":       "__start_gadfly",
		"zsh":        "#compdef gadfly",
		"fish":       "complete -c gadfly",
		"powershell": "Register-ArgumentCompleter -CommandName 'gadfly'",
	} {
		out, errOut, status := gadfly(t, Deps{}, "completion", shell)
		if status != 0 || errOut != "" || !strings.Contains(out, mark) {
			t.Errorf("gadfly completion %s: status %d, stderr %q, and the script lacks %q", shell, status, errOut, mark)
		}
		// The script asks the binary what can follow, so it names the hidden command and holds no command
		// of gadfly's own.
		if !strings.Contains(out, "__complete") || strings.Contains(out, "close-session") {
			t.Errorf("the script for %s does not ask gadfly, or holds a list of its commands", shell)
		}
	}
	for _, args := range [][]string{{"completion"}, {"completion", "tcsh"}, {"completion", "zsh", "bash"}} {
		out, errOut, status := gadfly(t, Deps{}, args...)
		if status != 2 || out != "" || errOut != "error: completion takes the name of one shell: bash, zsh, fish, powershell\n" {
			t.Errorf("gadfly %q: status %d, stdout %q, stderr %q", args, status, out, errOut)
		}
	}
}

func TestAShellIsOfferedWhatCanFollow(t *testing.T) {
	// The commands, with the one that prints the script, and nothing that is hidden.
	offered, directive := answers(t, "")
	for _, command := range []string{"doctor", "settings", "update", "completion", "queue", "batch", "sweep", "skills"} {
		if !slices.Contains(offered, command) {
			t.Errorf("the commands offered are %q, with no %s", offered, command)
		}
	}
	if directive != offerNothing {
		t.Errorf("after gadfly: directive %s, want no file", directive)
	}
	if offered, _ = answers(t, "batch", ""); slices.Contains(offered, "close-session-worker") || !slices.Contains(offered, "close-session") {
		t.Errorf("the verbs of batch offered are %q", offered)
	}

	for name, c := range map[string]struct {
		words     []string
		want      []string
		directive string
	}{
		"the shells":                        {[]string{"completion", ""}, []string{"bash", "zsh", "fish", "powershell"}, offerNothing},
		"the queue's sections":              {[]string{"queue", ""}, []string{"preflight", "requested", "mine", "all"}, offerNothing},
		"the queue's forms":                 {[]string{"queue", "--format", ""}, []string{"markdown", "json"}, offerNothing},
		"the forms of the settings":         {[]string{"settings", "--format", ""}, []string{"text", "json"}, offerNothing},
		"a second word of the queue":        {[]string{"queue", "mine", ""}, nil, offerNothing},
		"a command that takes no word":      {[]string{"doctor", ""}, nil, offerNothing},
		"the flags of a verb":               {[]string{"batch", "launch", "--"}, []string{"--dry-run", "--no-confirm", "--prompt-dir", "--wave"}, offerNothing},
		"the flags of the sweep, narrowed":  {[]string{"sweep", "--q"}, []string{"--quiet-repeats"}, offerNothing},
		"the plan file of a launch":         {[]string{"batch", "launch", ""}, nil, offerFiles},
		"the plan file of a wait":           {[]string{"batch", "wait", ""}, nil, offerFiles},
		"the prompt folder of a launch":     {[]string{"batch", "launch", "plan.json", "--prompt-dir", ""}, nil, offerFolders},
		"the number of a wave":              {[]string{"batch", "launch", "plan.json", "--wave", ""}, nil, offerNothing},
		"a pull request of a plan":          {[]string{"batch", "plan", ""}, nil, offerNothing},
		"the value of a setting, as a file": {[]string{"settings", "set", "cloneRoots", ""}, nil, offerFiles},
	} {
		offered, directive := answers(t, c.words...)
		if !slices.Equal(offered, c.want) || directive != c.directive {
			t.Errorf("%s: offered %q with directive %s, want %q with %s", name, offered, directive, c.want, c.directive)
		}
	}

	// The names that the binary itself holds: the skills, what doctor checks for, and the settings.
	if offered, _ = answers(t, "skills", "get", ""); !slices.Contains(offered, "gadfly-cli") || !slices.Contains(offered, "gadfly-review-pr") || len(offered) != 8 {
		t.Errorf("the skills offered are %q", offered)
	}
	if offered, _ = answers(t, "doctor", "--for", ""); !slices.Contains(offered, "gadfly-review-batch") || slices.Contains(offered, "bot") {
		t.Errorf("the targets of doctor offered are %q", offered)
	}
	for _, verb := range []string{"set", "unset"} {
		if offered, directive = answers(t, "settings", verb, ""); !slices.Contains(offered, "orgs") || !slices.Contains(offered, "sweep.checkSeconds") || directive != offerNothing {
			t.Errorf("the keys offered to settings %s are %q, with directive %s", verb, offered, directive)
		}
		// A key of the bot moved to orca-bots: set refuses it, and unset still removes it.
		if bot := slices.Contains(offered, "bot.name"); bot != (verb == "unset") {
			t.Errorf("settings %s offers bot.name: %v", verb, bot)
		}
	}
	// Each word comes with what it means, for a shell that shows it.
	out, _, _ := gadfly(t, Deps{}, "__complete", "skills", "get", "gadfly-pr-q")
	if !strings.HasPrefix(out, "gadfly-pr-queue\tShow the pull requests that wait on your review") {
		t.Errorf("gadfly __complete skills get gadfly-pr-q printed\n%s", out)
	}
}

func TestCompletionEndsWithNoNoticeOfANewerRelease(t *testing.T) {
	// A shell reads the script at each start, and asks what can follow at each press of the tab key. A
	// look for a newer release would read the settings, ask gh and write a file every time.
	// No program is on PATH, so that the look of the last command below asks no real gh.
	standin.Only(t)
	release := settingsMachine(t, "", nil)
	release.Version, release.PluginVersion = "3.4.0", "3.4.0"
	release.StderrIsTerminal = func() bool { return true }
	written := func() []string {
		var files []string
		_ = filepath.WalkDir(release.Home, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		return files
	}
	before := written()
	for _, args := range [][]string{{"completion", "zsh"}, {"__complete", "skills", "get", ""}, {"__completeNoDesc", "queue", ""}} {
		if out, errOut, status := gadfly(t, release, args...); out == "" || strings.Contains(errOut, "notice:") || status != 0 {
			t.Errorf("gadfly %q: status %d, stderr %q, %d bytes", args, status, errOut, len(out))
		}
	}
	if after := written(); !slices.Equal(after, before) {
		t.Errorf("a completion wrote %q", after)
	}
	// The same machine does give another command its look, so the checks above can fail.
	if _, _, status := gadfly(t, release, "settings"); status != 0 {
		t.Fatalf("gadfly settings: status %d", status)
	}
	if slices.Equal(written(), before) {
		t.Error("gadfly settings wrote nothing, so this test cannot tell a look from none")
	}
}
