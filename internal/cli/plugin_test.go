package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The binary and the plugin carry one version, so a skill MUST NOT name a command or a flag that the binary
// lacks. This test reads the plugin's text for every use of the gadfly command.

// pluginFiles returns the text that an agent reads: each skill's SKILL.md, its guide and its references, each
// file in core/references, each agent contract and each harness's runtime.md. A skill's steps are in its guide,
// which the binary prints, so a guide that names a command which the binary lacks is the worst case of all.
func pluginFiles(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..")
	var files []string
	for _, pattern := range []string{"skills/*/SKILL.md", "skill-guides/*.md", "skills/*/references/*.md", "core/references/*", "agents/*.md", "harnesses/*/runtime.md"} {
		found, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		if len(found) == 0 {
			t.Fatalf("no file matches %s; the plugin's layout changed and this test must follow it", pattern)
		}
		for _, f := range found {
			if info, err := os.Stat(f); err == nil && !info.IsDir() {
				files = append(files, f)
			}
		}
	}
	return files
}

var codeSpan = regexp.MustCompile("`([^`\n]+)`")

// commandTexts returns each code span, and each line inside a fenced block, that starts with "gadfly ".
func commandTexts(markdown string) []string {
	var texts []string
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			if strings.HasPrefix(trimmed, "gadfly ") {
				texts = append(texts, trimmed)
			}
			continue
		}
		for _, m := range codeSpan.FindAllStringSubmatch(line, -1) {
			if strings.HasPrefix(m[1], "gadfly ") {
				texts = append(texts, m[1])
			}
		}
	}
	return texts
}

// checkCommandText requires that the text names gadfly and a command of the tree, and that each --flag after
// the command exists on it. A text with no command is the first command itself, which is right only with one
// of its own flags, as in `gadfly --help`. A flag can stand in the brackets of a usage line, as in
// `gadfly update [--check | --plugins]`.
func checkCommandText(root *cobra.Command, text string) error {
	words := strings.Fields(text)
	for i, word := range words {
		words[i] = strings.TrimRight(strings.TrimLeft(word, "["), "]")
	}
	if len(words) == 0 || words[0] != root.Name() {
		return fmt.Errorf("%q does not start with %s", text, root.Name())
	}
	cmd, depth := root, 1
	for depth < len(words) {
		var next *cobra.Command
		for _, sub := range cmd.Commands() {
			if sub.Name() == words[depth] || sub.HasAlias(words[depth]) {
				next = sub
				break
			}
		}
		if next == nil {
			break
		}
		cmd, depth = next, depth+1
	}
	cmd.InitDefaultHelpFlag()
	cmd.InitDefaultVersionFlag()
	flags := 0
	for _, word := range words[depth:] {
		if !strings.HasPrefix(word, "--") || word == "--" {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(word, "--"), "=")
		name = strings.TrimRight(name, ".,;:)")
		if cmd.Flag(name) == nil {
			return fmt.Errorf("%q passes --%s, which `%s` does not have", text, name, cmd.CommandPath())
		}
		flags++
	}
	if cmd == root && flags == 0 {
		return fmt.Errorf("%q names no command of gadfly", text)
	}
	return nil
}

func TestThePluginNamesOnlyCommandsAndFlagsThatExist(t *testing.T) {
	root := newRoot(Deps{})
	for _, file := range pluginFiles(t) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range commandTexts(string(b)) {
			if err := checkCommandText(root, text); err != nil {
				t.Errorf("%s: %v", file, err)
			}
		}
	}
}

func TestCommandTextsFindsSpansAndFencedLines(t *testing.T) {
	markdown := strings.Join([]string{
		"Run `gadfly doctor` first, then `gadfly doctor --for bot`.",
		"The skill `gadfly-review-pr` is not a command, and neither is `gadfly`.",
		"```",
		"  gadfly doctor --fix",
		"echo gadfly doctor",
		"```",
		"A line that starts with gadfly doctor outside a block is prose.",
	}, "\n")
	want := []string{"gadfly doctor", "gadfly doctor --for bot", "gadfly doctor --fix"}
	got := commandTexts(markdown)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("texts = %q, want %q", got, want)
	}
}

func TestCheckCommandText(t *testing.T) {
	root := newRoot(Deps{})
	for _, ok := range []string{
		"gadfly doctor",
		"gadfly doctor --fix",
		"gadfly doctor --for <skill>",
		"gadfly doctor --for=bot --fix",
		"gadfly doctor --help",
		// The first command with a flag of its own, and a usage line with its brackets.
		"gadfly --help",
		"gadfly --version",
		"gadfly <command> --help",
		"gadfly update [--check | --plugins]",
		"gadfly queue [requested|mine|all] [--format markdown|json] [--exclude <qualifier>]...",
	} {
		if err := checkCommandText(root, ok); err != nil {
			t.Errorf("%v", err)
		}
	}
	for text, want := range map[string]string{
		"gadfly nope":             "names no command",
		"gadfly <command>":        "names no command",
		"gadfly 3.4.0":            "names no command",
		"gadfly --nope":           "passes --nope",
		"gadfly update [--nope]":  "passes --nope",
		"gadfly doctor --nope":    "passes --nope",
		"gadfly doctor --fixes":   "passes --fixes",
		"gadfly doctor --for=x y": "",
	} {
		err := checkCommandText(root, text)
		if want == "" {
			if err != nil {
				t.Errorf("%v", err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want one that says %q", text, err, want)
		}
	}
}
