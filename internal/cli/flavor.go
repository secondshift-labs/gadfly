package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/ghcli"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/update"
)

// The flavor commands. `gadfly method resolve` is what a review skill calls at its first step, and `gadfly
// flavor` is what a person calls: to see the chain, to write the resolved folder ahead of a review, to check
// the overrides, and to record that an override was compared with the file that it replaces.

// methodHarnesses are the names that --harness takes.
var methodHarnesses = []string{"claude", "pi", "codex"}

const flavorNotes = `A flavor is a team's or an organization's review material and defaults, on top of gadfly's own.
The setting flavor names its folder, and so does the variable GADFLY_FLAVOR. An empty variable turns it off.
With no word, flavor prints the flavors in effect, from the chosen one down to the default one.
Exits 0 when done, 1 when check finds an override that is behind or a word that it does not know, and 3 for a fault.`

const flavorExamples = `gadfly flavor
gadfly flavor check
gadfly flavor keep overrides/core/lenses/security.md`

// flavorRequest is one resolve of the flavor in effect. root is the plugin's folder at a review, and has no
// text ahead of one, where the default flavor's files are the binary's own copy.
func (d Deps) flavorRequest(root string) flavor.Request {
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	return flavor.Request{Settings: d.settingsEnv(), Version: d.version(), PluginVersion: d.pluginVersion(),
		Root: root, Core: shipped.Core, Now: now()}
}

// flavorError gives a kind to an error of the flavor package. A fault in a flavor exits 3 with the file's
// name. A resolved folder that could not be written exits 3 with the command that writes it ahead of time. A
// plugin of another major version exits 1. Anything else is an error of the settings.
func flavorError(err error) error {
	var notWritten *flavor.NotWritten
	if errors.As(err, &notWritten) {
		// At a review the folder's name came from the plugin's files, so the command that writes the folder
		// has to read those too. The plain command reads the binary's own copy, which names another folder
		// where the plugin is at another release.
		if notWritten.Root != "" {
			return fault(notWritten.Error(), "run `gadfly flavor resolve --root "+shellWord(notWritten.Root)+"` in a terminal, where the folder can be written")
		}
		return fault(notWritten.Error(), "gadfly flavor resolve")
	}
	var mismatch *flavor.MajorMismatch
	if errors.As(err, &mismatch) {
		return refused(mismatch.Error(), "gadfly update")
	}
	var bad *flavor.Fault
	if errors.As(err, &bad) {
		return fault(bad.Error(), bad.Fix)
	}
	return settingsError(err)
}

// flavorAhead writes the resolved folder of the flavor in effect ahead of a review, from the binary's own
// copy of the default flavor's files, and returns what it found. With the default flavor alone it writes
// nothing.
func (d Deps) flavorAhead() (*flavor.Result, error) {
	return flavor.Resolve(d.flavorRequest(""))
}

// flavorAheadFrom is flavorAhead from the files of a plugin's folder, which is what a review reads. It
// gives the folder that a review of that plugin looks for, also where the plugin is at another release
// than this gadfly.
func (d Deps) flavorAheadFrom(root string) (*flavor.Result, error) {
	return flavor.Resolve(d.flavorRequest(root))
}

// flavorAheadQuietly is flavorAhead for a command whose own work is something else: a settings change, an
// update, a sweep. A flavor that cannot be resolved does not stop that work. It is said as a warning, and a
// review then says it again where it stops.
func (d Deps) flavorAheadQuietly() {
	if _, err := d.flavorAhead(); err != nil && !d.isRegistryFault(err) {
		d.warn("the flavor's resolved folder was not written ahead of time: %s", err)
	}
}

func newMethod(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "method",
		Short: "Answer what a review skill asks at its first step",
		Long: `A review skill runs gadfly method resolve once, and reads its review material where the answer says.
A person has gadfly flavor for the same question.`,
		Annotations: map[string]string{holdsCommands: "true"},
		Args:        cobra.NoArgs,
		RunE:        func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	var root, harnessName string
	resolve := &cobra.Command{
		Use:   "resolve",
		Short: "Print the flavor in effect and the folder that holds its review material",
		Long: `It prints lines of key: value. core: names the folder that the review reads its material from.
With the default flavor alone that is the plugin's own core folder, and no folder is written.
With a flavor on top it is a folder under ~/.local/state/gadfly/resolved.
This command writes that folder when it is not there.
routing.dispatchOn: names the reviews that run each lens that routing selects.
Each coverage: line is one that the review copies into its Coverage section.
Exits 0 when done, 1 when the plugin and gadfly are two major versions, and 3 for a fault in a flavor.`,
		Example: "gadfly method resolve --root ~/.claude/plugins/cache/gadfly/gadfly/4.0.0 --harness claude",
		// An agent reads the output at every review. A notice of a newer release would be one more line in it.
		Annotations: map[string]string{noNotice: "true"},
		Args:        cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			if root == "" {
				return usage("method resolve takes --root, the folder of the gadfly plugin")
			}
			if harnessName != "" && !slices.Contains(methodHarnesses, harnessName) {
				return usage("--harness takes " + strings.Join(methodHarnesses, ", ") + ", and got '" + harnessName + "'")
			}
			// With review in the setting extensions.syncOn, an extension of the flavor's chain whose last
			// answer is older than extensions.reviewMaxAgeHours is asked for its flavor now, and the review
			// waits for it. One that does not answer stops nothing: the review reads the folder of its last
			// answer, and Coverage says so.
			req := deps.flavorRequest(root)
			req.Refresh = deps.reviewRefresh(cmd.Context())
			res, err := flavor.Resolve(req)
			if err != nil {
				return flavorError(err)
			}
			lines := []string{"flavor: " + res.Chain.String(), "core: " + res.CoreDir}
			set, err := deps.methodSettings(harnessName, res.Chain)
			if err != nil {
				return flavorError(err)
			}
			lines = append(lines, set...)
			for _, line := range res.Coverage {
				lines = append(lines, "coverage: "+line)
			}
			_, err = fmt.Fprintln(deps.Stdout, strings.Join(lines, "\n"))
			return err
		}),
	}
	resolve.Flags().StringVar(&root, "root", "", "The folder of the gadfly plugin, which holds its core folder")
	resolve.Flags().StringVar(&harnessName, "harness", "", "The harness that the review runs in, for the model of a lens tier")
	names(resolve.Flags(), "root", "folder")
	names(resolve.Flags(), "harness", strings.Join(methodHarnesses, "|"))
	requires(resolve.Flags(), "root")
	_ = resolve.RegisterFlagCompletionFunc("harness", words(methodHarnesses...))
	cmd.AddCommand(resolve)
	return cmd
}

// methodSettings returns the lines of the settings that a review reads. There is one line for each lens tier
// whose model the settings or a flavor set for a harness, in the order of the tiers. With no harness, and for
// a harness that takes no model from the settings, there is none. Then routing.dispatchOn follows, always.
// Then riskRulesDir follows where something sets it, and risk.verdict where it is off. Their built-in values
// are the review script's own defaults, so those lines are left out.
//
// chain is the chain that the resolve built, and the flavor's defaults are read from it. The settings would
// read the chain again on their own, from the records on the machine. Where a review just refreshed an
// extension's flavor and the record could not be written, that is the folder of an older answer, or none.
func (d Deps) methodSettings(harnessName string, chain flavor.Chain) ([]string, error) {
	env := d.settingsEnv()
	env.Flavor = func(settings.Env, string) (func(string) (any, string, bool), error) { return flavor.Defaults(chain) }
	s, err := settings.Load(env)
	if err != nil {
		return nil, err
	}
	value, err := s.Resolve("lensModels")
	if err != nil {
		return nil, err
	}
	models, _ := value.V.(map[string]map[string]string)
	var lines []string
	for _, tier := range settings.LensTiers {
		if model := models[harnessName][tier]; harnessName != "" && model != "" {
			lines = append(lines, "model."+tier+": "+model)
		}
	}
	reviews, _, err := s.List("routing.dispatchOn")
	if err != nil {
		return nil, err
	}
	if len(reviews) == 0 {
		lines = append(lines, "routing.dispatchOn: none")
	} else {
		lines = append(lines, "routing.dispatchOn: "+strings.Join(reviews, ", "))
	}
	rules, err := s.Resolve("riskRulesDir")
	if err != nil {
		return nil, err
	}
	if rules.Source != settings.FromBuiltIn {
		lines = append(lines, "riskRulesDir: "+rules.V.(string))
	}
	verdict, err := s.Resolve("risk.verdict")
	if err != nil {
		return nil, err
	}
	if verdict.V == "off" {
		lines = append(lines, "risk.verdict: off")
	}
	return lines, nil
}

func newFlavor(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "flavor",
		Short:   "Show the flavor in effect, and check and keep its overrides",
		Long:    flavorNotes,
		Example: flavorExamples,
		Args:    cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			chosen, err := flavor.Chosen(deps.settingsEnv())
			if err != nil {
				return flavorError(err)
			}
			chain, err := flavor.Load(chosen, flavor.Major(deps.pluginVersion()), deps.settingsEnv())
			if err != nil {
				return flavorError(err)
			}
			lines := []string{"flavor: " + chain.String()}
			width := 0
			for _, layer := range chain {
				width = max(width, len(layer.Name))
			}
			for _, layer := range chain {
				lines = append(lines, fmt.Sprintf("  %-*s  %s", width, layer.Name, layer.Dir))
			}
			_, err = fmt.Fprintln(deps.Stdout, strings.Join(lines, "\n"))
			return err
		}),
	}
	var aheadRoot string
	resolveAhead := &cobra.Command{
		Use:   "resolve",
		Short: "Write the folder that a review reads, ahead of the review",
		Long: `With a flavor on top of the default one, a review reads its material from one folder.
That folder is under ~/.local/state/gadfly/resolved, and a review writes it where it can.
Codex's sandbox refuses the write, so a review there needs the folder written ahead of time.
gadfly settings set flavor, gadfly update and gadfly sweep write it too.
With --root, the default flavor's files are the ones of that plugin, as a review reads them.
With the default flavor alone, no folder is written.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			res, err := deps.flavorAheadFrom(aheadRoot)
			if err != nil {
				return flavorError(err)
			}
			if res.Dir == "" {
				_, err = fmt.Fprintln(deps.Stdout, "flavor: default\nnothing to write: a review of the default flavor reads the plugin's own files")
				return err
			}
			_, err = fmt.Fprintf(deps.Stdout, "flavor: %s\nresolved: %s\n", res.Chain, res.Dir)
			return err
		}),
	}
	resolveAhead.Flags().StringVar(&aheadRoot, "root", "", "Read the default flavor's files from this plugin folder, as a review does")
	names(resolveAhead.Flags(), "root", "folder")
	cmd.AddCommand(
		&cobra.Command{
			Use:   "check",
			Short: "Check every flavor in effect, and name each override that is behind",
			Long: `An override is behind when the file that it replaces changed since the override recorded it.
For each one it shows how that file changed between the recorded version and this gadfly's.
It fetches the older file from gadfly's repository with gh.
When it cannot, it says so, and shows the override against the file as it is now.
It also names each word of a flavor's defaults.json that this gadfly does not know.
Exits 0 when every override is current, 1 when one is behind or such a word is there, and 3 for a fault.`,
			Args: cobra.NoArgs,
			RunE: run(func(cmd *cobra.Command, _ []string) error { return deps.flavorCheck(cmd.Context()) }),
		},
		&cobra.Command{
			Use:   "keep <file>",
			Short: "Record that an override was compared with the file that it replaces, and stays",
			Long: `Run it in the flavor's source, on the override's own file, after you read what flavor check printed.
It writes the hash and the version of the file that the override replaces now into the override's record.
It changes nothing else in the file. It also writes the record of a new override.`,
			Example: "gadfly flavor keep overrides/core/lenses/security.md",
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 1 {
					return usage("flavor keep takes one file, an override in a flavor's overrides folder")
				}
				return nil
			},
			RunE: run(func(_ *cobra.Command, args []string) error {
				record, err := flavor.Keep(args[0], deps.pluginVersion(), deps.settingsEnv(), shipped.Core)
				if err != nil {
					return flavorError(err)
				}
				of := "gadfly " + record.ReplacesVersion
				if record.Below != flavor.DefaultName {
					of = "the flavor " + record.Below
				}
				_, err = fmt.Fprintf(deps.Stdout, "kept %s: it replaces %s of %s (sha256 %s)\n", args[0], record.Path, of, record.ReplacesSum)
				return err
			}),
		},
		resolveAhead,
	)
	return cmd
}

// flavorCheck is `gadfly flavor check`.
func (d Deps) flavorCheck(ctx context.Context) error {
	chosen, err := flavor.Chosen(d.settingsEnv())
	if err != nil {
		return flavorError(err)
	}
	gh := ghcli.Client{Run: d.Run}
	fetch := func(ctx context.Context, version, path string) ([]byte, error) {
		return gh.FileAtTag(ctx, update.Repo, "v"+strings.TrimPrefix(version, "v"), path)
	}
	report, err := flavor.Check(ctx, chosen, d.pluginVersion(), d.settingsEnv(), shipped.Core, fetch)
	if err != nil {
		return flavorError(err)
	}
	lines := []string{"flavor: " + report.Chain.String()}
	// A word of a default that this gadfly does not know is a word of a later gadfly, or a typing mistake.
	// Nobody else tells the two apart, so each is said here, and the check does not pass with one.
	for _, line := range report.Unknown {
		lines = append(lines, "unknown  "+line)
	}
	if len(report.Unknown) > 0 {
		lines = append(lines, "  such a word is left out of the setting's value, and for update.attestation it counts as required and for risk.verdict as on.",
			"  mend the word, or leave it for the gadfly that knows it.")
	}
	if len(report.Chain) > 0 && len(report.Verdicts) == 0 {
		lines = append(lines, "it has no override")
	}
	for _, v := range report.Verdicts {
		if !v.Behind {
			lines = append(lines, "current  "+v.Path+" by "+v.Flavor)
			continue
		}
		lines = append(lines, "behind   "+v.Path+" by "+v.Flavor)
		below := "gadfly's " + v.Path
		if v.Below != flavor.DefaultName {
			below = v.Path + " of the flavor " + v.Below
		}
		switch {
		case v.FetchErr != "":
			was := "the version that the override recorded"
			if v.ReplacesVersion != "" {
				was = "gadfly " + v.ReplacesVersion
			}
			now := ", and is now the file of gadfly " + d.pluginVersion()
			if v.Below != flavor.DefaultName {
				// A file of another flavor has no gadfly version.
				now = ""
			}
			lines = append(lines, "  "+below+" changed since "+was+now+".",
				"  the older file could not be read: "+v.FetchErr,
				"  the override against the file as it is now (- the file, + the override):")
			for _, line := range v.Against {
				lines = append(lines, "    "+line)
			}
		case v.Changed != nil:
			lines = append(lines, "  "+below+" changed from gadfly "+v.ReplacesVersion+" to gadfly "+d.pluginVersion()+":")
			for _, line := range v.Changed {
				lines = append(lines, "    "+line)
			}
		default:
			lines = append(lines, "  "+below+" is the same in gadfly "+v.ReplacesVersion+" and in gadfly "+d.pluginVersion()+", so the record's hash is of some other text.")
		}
		// The file is one word of the command, so that the line can be pasted where its path holds a space.
		lines = append(lines, "  compare "+v.File+" with it. Then run `gadfly flavor keep "+shellWord(v.File)+"` in the flavor's source.")
	}
	if _, err := fmt.Fprintln(d.Stdout, strings.Join(lines, "\n")); err != nil {
		return err
	}
	if report.Behind > 0 || len(report.Unknown) > 0 {
		return &Error{Kind: Refused}
	}
	return nil
}
