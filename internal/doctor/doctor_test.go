package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

const (
	loggedIn     = `{"hosts":{"github.com":[{"state":"success","active":true,"host":"github.com","login":"octo","scopes":"gist, read:org, repo"}]}}`
	orcaReady    = `{"ok":true,"result":{"app":{"running":true},"runtime":{"state":"ready","reachable":true}}}`
	loupeCurrent = `{"loupe":1,"loupeVersion":"0.26.0"}`
)

// orcaSchema is the schema of an Orca that has every command and flag that gadfly uses. It is made from the
// table, so that a new use needs no change here.
var orcaSchema = func() string {
	var schema struct {
		SchemaVersion int            `json:"schemaVersion"`
		Commands      []orca.Command `json:"commands"`
	}
	schema.SchemaVersion = 1
	for _, u := range orca.Uses {
		schema.Commands = append(schema.Commands, orca.Command{Command: u.Command, Flags: append([]string{"help"}, u.Flags...)})
	}
	text, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	return string(text)
}()

// machine gives a test a PATH that holds a working stand-in for every program that the rows probe, except git
// and the ones that the test leaves out.
func machine(t *testing.T, without ...string) *standin.Dir {
	t.Helper()
	d := standin.Only(t)
	add := func(name string, answers ...standin.Answer) {
		if !slices.Contains(without, name) {
			d.Add(name, answers...)
		}
	}
	// git is never stood in for, so it is missing here. The tests that use this machine leave its row out.
	for _, name := range []string{"python3", "jq", "bash", "lsof", "mise", "claude"} {
		add(name, standin.Answer{Stdout: name + " 1.0\n"})
	}
	add("gh",
		standin.Answer{When: []string{"--version"}, Stdout: "gh version 2.86.0\n"},
		standin.Answer{When: []string{"auth", "status"}, Stdout: loggedIn},
	)
	add("loupe", standin.Answer{When: []string{"--version", "--json"}, Stdout: loupeCurrent})
	add("orca",
		standin.Answer{When: []string{"status"}, Stdout: orcaReady},
		standin.Answer{When: []string{"agent-context"}, Stdout: orcaSchema},
	)
	return d
}

// noSettings is a machine with no settings file and no settings variable. Its home folder is never made, and
// sits in a folder that can be written, as a person's does.
var noSettings = settings.Env{Home: filepath.Join(os.TempDir(), "gadfly-doctor-test-home")}

// someOrgs is noSettings with one organization for the queue to search, from the variable.
var someOrgs = settings.Env{Home: noSettings.Home, Lookup: func(name string) (string, bool) {
	if name == "GITHUB_ORGS" {
		return "acme", true
	}
	return "", false
}}

func env() Env {
	return Env{Run: proc.OS{}, Version: "v3.1.0-4-gabc1234", PluginVersion: "3.1.0", Settings: someOrgs}
}

// withoutGit drops the git row, which needs the real git that the stand-in folder leaves out.
func withoutGit() []Check {
	return slices.DeleteFunc(slices.Clone(Checks), func(c Check) bool { return c.ID == "git" })
}

func doctor(t *testing.T, e Env, target string, checks []Check) (string, int, error) {
	t.Helper()
	var out bytes.Buffer
	gaps, err := run(context.Background(), &out, e, target, checks)
	return out.String(), gaps, err
}

func TestAMachineWithEverythingHasNoGap(t *testing.T) {
	machine(t)
	out, gaps, err := doctor(t, env(), "", withoutGit())
	if err != nil {
		t.Fatal(err)
	}
	if gaps != 0 {
		t.Errorf("gaps = %d, want 0\n%s", gaps, out)
	}
	want := `ok    python3         python3 runs
ok    jq              jq runs
ok    bash            bash runs
ok    gh              the GitHub CLI runs
ok    gh-login        gh is logged in with the repo and read:org scopes (octo)
ok    loupe           loupe is 0.26.0 or later (0.26.0)
ok    lsof            lsof runs
note  mise            mise, which marks an untrusted pull request's config (present)
ok    claude          Claude Code runs
ok    orca            orca is on PATH
ok    orca-runtime    Orca's runtime is reachable
ok    orca-schema     Orca has the commands and flags that gadfly uses
skip  plugin-version  the gadfly plugin in each harness is at this binary's version (this build is not a release)
ok    settings        the settings can be read and every key is known (no file)
ok    flavor          the flavor in effect can be used (default)
ok    orgs            the queue has organizations to search (acme)
note  clone-roots     each folder of local clones is there (none set, so a batch looks among Orca's repositories and under the folder that it starts in)
ok    sweep-lock      the folder of the sweep's lock can be written
`
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
}

func TestTheRealGitRowRuns(t *testing.T) {
	standin.Only(t, "git")
	out, gaps, err := doctor(t, env(), "", Checks[:1])
	if err != nil || gaps != 0 || out != "ok    git  git runs\n" {
		t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
	}
}

func TestAMissingProgramIsAGapAndItsDependentsAreSkipped(t *testing.T) {
	machine(t, "gh", "orca", "loupe", "mise")
	out, gaps, err := doctor(t, env(), "", withoutGit())
	if err != nil {
		t.Fatal(err)
	}
	if gaps != 3 {
		t.Errorf("gaps = %d, want 3", gaps)
	}
	for _, want := range []string{
		"gap   gh              the GitHub CLI runs\nerror: gh is not on PATH\nfix: install the GitHub CLI from https://cli.github.com\n",
		"skip  gh-login        gh is logged in with the repo and read:org scopes (needs gh)\n",
		"gap   loupe           loupe is 0.26.0 or later\nerror: loupe is not on PATH\nfix: gadfly doctor --fix\n",
		"note  mise            mise, which marks an untrusted pull request's config (absent)\n",
		"gap   orca            orca is on PATH\nerror: orca is not on PATH\nfix: install Orca and put its CLI on PATH\n",
		"skip  orca-runtime    Orca's runtime is reachable (needs orca)\n",
		"skip  orca-schema     Orca has the commands and flags that gadfly uses (needs orca)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestAMissingBashIsANoteForAReviewSkillAndAGapForABatch(t *testing.T) {
	row := []Check{Checks[slices.IndexFunc(Checks, func(c Check) bool { return c.ID == "bash" })]}
	// In Claude Code, the hook that keeps gadfly's agents from writing is a bash script. Without bash the
	// hook is off, and no review stops, so the three review skills get a note.
	for _, target := range []string{Local, PR, Repo} {
		machine(t, "bash")
		out, gaps, err := doctor(t, env(), target, row)
		want := "note  bash  bash runs (not on PATH, so in Claude Code the hook that keeps gadfly's agents from writing to GitHub is off)\n"
		if err != nil || gaps != 0 || out != want {
			t.Errorf("--for %s: gaps %d, err %v\n%s", target, gaps, err, out)
		}
	}
	// The batch skill's terminal runs a repository's setup with bash: a gap there, and in a run of every row.
	for _, target := range []string{Batch, Bot, ""} {
		machine(t, "bash")
		out, gaps, err := doctor(t, env(), target, row)
		if err != nil || gaps != 1 || out != "gap   bash  bash runs\nerror: bash is not on PATH\nfix: install bash\n" {
			t.Errorf("--for %q: gaps %d, err %v\n%s", target, gaps, err, out)
		}
	}
	// With bash there, every target gets the same row.
	machine(t)
	if out, gaps, err := doctor(t, env(), Local, row); err != nil || gaps != 0 || out != "ok    bash  bash runs\n" {
		t.Errorf("with bash: gaps %d, err %v\n%s", gaps, err, out)
	}
}

func TestAPresentProgramThatFailsIsAFault(t *testing.T) {
	d := machine(t, "jq")
	d.Add("jq", standin.Answer{Stderr: "jq: broken\n", Status: 2})
	out, _, err := doctor(t, env(), "", withoutGit())
	var fault *Fault
	if !errors.As(err, &fault) {
		t.Fatalf("err = %v, want a fault", err)
	}
	if fault.Msg != "the check jq failed: `jq --version` exited with status 2" {
		t.Errorf("fault = %q", fault.Msg)
	}
	// The run ends at the row that met the fault.
	if !strings.HasSuffix(out, "python3 runs\n") {
		t.Errorf("output goes past the fault:\n%s", out)
	}
}

func TestForKeepsOnlyOneSkillsRows(t *testing.T) {
	machine(t)
	for target, want := range map[string][]string{
		Local: {"python3", "jq", "bash", "plugin-version", "settings", "flavor"},
		PR:    {"python3", "jq", "bash", "gh", "gh-login", "loupe", "plugin-version", "settings", "flavor"},
		Repo:  {"python3", "jq", "bash", "plugin-version", "settings", "flavor"},
		Batch: {"bash", "gh", "gh-login", "loupe", "lsof", "mise", "claude", "orca", "orca-runtime", "orca-schema", "plugin-version", "settings", "flavor", "orgs", "clone-roots", "sweep-lock"},
		// The queue is Go, so its skill needs no jq, bash or node.
		Queue:       {"gh", "gh-login", "plugin-version", "settings", "flavor", "orgs"},
		Feedback:    {"gh", "gh-login", "plugin-version", "settings", "flavor"},
		Description: {"gh", "gh-login", "plugin-version", "settings", "flavor"},
		// The bot runs the batch skill's sweep, so it gets each of that skill's rows.
		Bot: {"bash", "gh", "gh-login", "loupe", "lsof", "mise", "claude", "orca", "orca-runtime", "orca-schema", "plugin-version", "settings", "flavor", "orgs", "clone-roots", "sweep-lock"},
	} {
		out, _, err := doctor(t, env(), target, withoutGit())
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		var got []string
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			got = append(got, strings.Fields(line)[1])
		}
		if !slices.Equal(got, want) {
			t.Errorf("--for %s ran %q, want %q", target, got, want)
		}
	}
}

func TestForRefusesAnotherName(t *testing.T) {
	_, _, err := doctor(t, env(), "gadfly-review", Checks)
	if !errors.Is(err, ErrUnknownTarget) {
		t.Fatalf("err = %v, want ErrUnknownTarget", err)
	}
	if !strings.Contains(err.Error(), `"gadfly-review"`) || !strings.Contains(err.Error(), "gadfly-pr-queue") {
		t.Errorf("err = %v, want it to name the value and the names that it takes", err)
	}
}

func TestTheLoginRow(t *testing.T) {
	for name, c := range map[string]struct {
		answer standin.Answer
		want   string
	}{
		"not logged in": {standin.Answer{Stdout: `{"hosts":{}}`},
			"error: gh has no working login\nfix: gh auth login\n"},
		"logged in to two hosts, and to none that gh uses": {standin.Answer{Stdout: `{"hosts":{` +
			`"ghe.example.test":[{"state":"success","active":true,"login":"one","scopes":"repo, read:org"}],` +
			`"git.example.test":[{"state":"success","active":true,"login":"two","scopes":"repo, read:org"}]}}`},
			"error: gh has no working login\nfix: gh auth login\n"},
		"the only host has a bad token": {standin.Answer{Stdout: `{"hosts":{"ghe.example.test":[{"state":"error","active":true,"login":"octo","scopes":""}]}}`},
			"error: gh has no working login on ghe.example.test\nfix: gh auth login --hostname ghe.example.test\n"},
		"lacks a scope": {standin.Answer{Stdout: `{"hosts":{"github.com":[{"state":"success","active":true,"login":"octo","scopes":"gist, repo"}]}}`},
			"error: the gh login octo lacks the scope read:org\nfix: gh auth refresh -s repo,read:org\n"},
		"lacks both": {standin.Answer{Stdout: `{"hosts":{"github.com":[{"state":"success","active":true,"login":"octo","scopes":"gist"}]}}`},
			"error: the gh login octo lacks the scope repo and read:org\nfix: gh auth refresh -s repo,read:org\n"},
		"a wider scope": {standin.Answer{Stdout: `{"hosts":{"github.com":[{"state":"success","active":true,"login":"octo","scopes":"admin:org, repo"}]}}`},
			"ok    gh-login        gh is logged in with the repo and read:org scopes (octo)\n"},
		"no scopes reported": {standin.Answer{Stdout: `{"hosts":{"github.com":[{"state":"success","active":true,"login":"octo","scopes":""}]}}`},
			"ok    gh-login        gh is logged in with the repo and read:org scopes (octo, with a token that reports no scopes)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.Only(t)
			d.Add("gh", standin.Answer{When: []string{"--version"}}, standin.Answer{When: []string{"auth"}, Stdout: c.answer.Stdout})
			out, _, err := doctor(t, env(), Feedback, Checks)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("output lacks %q:\n%s", c.want, out)
			}
		})
	}

	d := standin.Only(t)
	d.Add("gh", standin.Answer{When: []string{"--version"}}, standin.Answer{When: []string{"auth"}, Stderr: "unknown flag: --json\n", Status: 1})
	_, _, err := doctor(t, env(), Feedback, Checks)
	var fault *Fault
	if !errors.As(err, &fault) || !strings.Contains(fault.Msg, "unknown flag: --json") || fault.Fix == "" {
		t.Errorf("err = %v, want a fault with a fix", err)
	}
}

func TestTheLoupeRow(t *testing.T) {
	loupeRow := []Check{Checks[slices.IndexFunc(Checks, func(c Check) bool { return c.ID == "loupe" })]}
	for name, c := range map[string]struct {
		stdout string
		want   string
	}{
		"old":  {`{"loupeVersion":"0.12.0"}`, "gap   loupe  loupe is 0.26.0 or later\nerror: loupe 0.12.0 is older than 0.26.0\nfix: loupe update\n"},
		"dev":  {`{"loupeVersion":"dev"}`, "ok    loupe  loupe is 0.26.0 or later (dev)\n"},
		"next": {`{"loupeVersion":"1.2.3"}`, "ok    loupe  loupe is 0.26.0 or later (1.2.3)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.Only(t)
			d.Add("loupe", standin.Answer{Stdout: c.stdout})
			out, _, err := doctor(t, env(), "", loupeRow)
			if err != nil {
				t.Fatal(err)
			}
			if out != c.want {
				t.Errorf("output %q, want %q", out, c.want)
			}
		})
	}
	for name, stdout := range map[string]string{"prints nothing": "", "not three numbers": `{"loupeVersion":"latest"}`} {
		t.Run(name, func(t *testing.T) {
			d := standin.Only(t)
			d.Add("loupe", standin.Answer{Stdout: stdout})
			_, _, err := doctor(t, env(), "", loupeRow)
			var fault *Fault
			if !errors.As(err, &fault) || !strings.Contains(fault.Fix, "which -a loupe") {
				t.Errorf("err = %v, want a fault whose fix names `which -a loupe`", err)
			}
		})
	}
}

// orcaRows returns the three rows about Orca. A run for the bot holds the batch skill's rows too, and a test
// of the Orca rows has no stand-in for their programs.
func orcaRows() []Check {
	var rows []Check
	for _, c := range Checks {
		if strings.HasPrefix(c.ID, "orca") {
			rows = append(rows, c)
		}
	}
	return rows
}

func TestTheOrcaRows(t *testing.T) {
	d := standin.Only(t)
	d.Add("orca",
		standin.Answer{When: []string{"status"}, Stdout: `{"result":{"runtime":{"state":"stopped","reachable":false}}}`},
		standin.Answer{When: []string{"agent-context"}, Stdout: `{"commands":[{"command":"status","flags":["help"]}]}`},
	)
	out, gaps, err := doctor(t, env(), Bot, orcaRows())
	if err != nil {
		t.Fatal(err)
	}
	if gaps != 2 {
		t.Errorf("gaps = %d, want 2", gaps)
	}
	for _, want := range []string{
		"error: Orca's runtime is stopped\nfix: orca open\n",
		// Every use that this Orca lacks is named, in the table's order.
		"error: this Orca no longer has orca status --json, orca agent-context, orca repo list, ",
		", orca orchestration worker-start\nfix: update gadfly\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	// Orca refuses while its runtime is not ready. That is the gap that the row exists for, with Orca's words.
	d = standin.Only(t)
	d.Add("orca",
		standin.Answer{When: []string{"status"}, Stdout: `{"ok":false,"error":{"code":"x","message":"no runtime is running"}}`, Status: 1},
		standin.Answer{When: []string{"agent-context"}, Stdout: orcaSchema},
	)
	out, gaps, err = doctor(t, env(), Bot, orcaRows())
	if err != nil || gaps != 1 {
		t.Fatalf("gaps %d, err %v", gaps, err)
	}
	if want := "error: Orca's runtime did not answer: no runtime is running\nfix: orca open\n"; !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
	// The row after it still runs.
	if !strings.Contains(out, "ok    orca-schema") {
		t.Errorf("the schema row did not run:\n%s", out)
	}

	d = standin.Only(t)
	d.Add("orca", standin.Answer{Stdout: `{"result":{}}`})
	_, _, err = doctor(t, env(), Bot, orcaRows())
	var fault *Fault
	if !errors.As(err, &fault) || !strings.Contains(fault.Msg, "has no field result.runtime") {
		t.Errorf("err = %v, want a fault that names the field", err)
	}
}

func TestAnOrcaFromBeforeBotsIsAGapForTheBotAlone(t *testing.T) {
	// This Orca has each command that a batch uses, and none that only the bot uses.
	var schema struct {
		Commands []orca.Command `json:"commands"`
	}
	for _, u := range orca.Uses {
		if !u.Bot {
			schema.Commands = append(schema.Commands, orca.Command{Command: u.Command, Flags: u.Flags})
		}
	}
	text, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	row := func(target string) (string, int) {
		t.Helper()
		d := standin.Only(t)
		d.Add("orca",
			standin.Answer{When: []string{"status"}, Stdout: orcaReady},
			standin.Answer{When: []string{"agent-context"}, Stdout: string(text)},
		)
		out, gaps, err := doctor(t, env(), target, orcaRows())
		if err != nil {
			t.Fatal(err)
		}
		return out, gaps
	}
	// The batch skill loses nothing.
	if out, gaps := row(Batch); gaps != 0 || !strings.Contains(out, "ok    orca-schema") {
		t.Errorf("for the batch skill: %d gaps\n%s", gaps, out)
	}
	// The bot cannot work with it, and the fix names Orca.
	out, gaps := row(Bot)
	if gaps != 1 || !strings.Contains(out, "error: this Orca does not have orca bot list, orca repo add, ") ||
		!strings.Contains(out, ", which the bot uses\nfix: update Orca, and update gadfly where Orca is current\n") {
		t.Errorf("for the bot: %d gaps\n%s", gaps, out)
	}
	// A run of every row says so, and counts no gap: a machine with no bot loses nothing.
	out, gaps = row("")
	if gaps != 0 || !strings.Contains(out, "note  orca-schema") || !strings.Contains(out, "only `gadfly bot` uses them") {
		t.Errorf("for every row: %d gaps\n%s", gaps, out)
	}

	// An Orca that lacks a command of the batch is a gap for the batch skill, which is told of that command
	// alone, and for the bot, which is told of every one.
	d := standin.Only(t)
	d.Add("orca",
		standin.Answer{When: []string{"status"}, Stdout: orcaReady},
		standin.Answer{When: []string{"agent-context"}, Stdout: `{"commands":[{"command":"status","flags":["json"]},{"command":"agent-context","flags":["json"]}]}`},
	)
	out, gaps, err = doctor(t, env(), Batch, orcaRows())
	if err != nil {
		t.Fatal(err)
	}
	if gaps != 1 || !strings.Contains(out, "error: this Orca no longer has orca repo list, ") || strings.Contains(out, "orca bot list") ||
		!strings.Contains(out, "orca terminal close\nfix: update gadfly\n") {
		t.Errorf("for the batch skill, with a batch command gone: %d gaps\n%s", gaps, out)
	}
}

func TestThePluginVersionRow(t *testing.T) {
	row := []Check{Checks[slices.IndexFunc(Checks, func(c Check) bool { return c.ID == "plugin-version" })]}
	release := Env{Run: proc.OS{}, Version: "3.2.0", PluginVersion: "3.2.0", Settings: noSettings}
	claude := func(version string) standin.Answer {
		return standin.Answer{When: []string{"plugin", "list", "--json"}, Stdout: `[{"id":"other@market","version":"9.9.9"},{"id":"gadfly@gadfly","version":"` + version + `"}]`}
	}
	codex := func(version string) standin.Answer {
		return standin.Answer{When: []string{"plugin", "list", "--json"}, Stdout: `{"installed":[{"pluginId":"gadfly@gadfly","version":"` + version + `"}],"available":[]}`}
	}
	pi := func(source string) standin.Answer {
		return standin.Answer{When: []string{"list"}, Stdout: "Packages:\n  " + source + "\n"}
	}

	t.Run("every harness at the version", func(t *testing.T) {
		d := standin.Only(t)
		d.Add("claude", claude("3.2.0"))
		d.Add("codex", codex("3.2.0"))
		d.Add("pi", pi("git:github.com/secondshift-labs/gadfly@v3.2.0"))
		out, gaps, err := doctor(t, release, "", row)
		if err != nil || gaps != 0 || !strings.HasSuffix(out, "(claude, codex, pi)\n") {
			t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
		}
	})
	t.Run("one harness behind", func(t *testing.T) {
		d := standin.Only(t)
		d.Add("claude", claude("3.2.0"))
		d.Add("pi", pi("git:github.com/secondshift-labs/gadfly@v3.1.0"))
		out, gaps, err := doctor(t, release, "", row)
		if err != nil || gaps != 1 {
			t.Fatalf("gaps %d, err %v", gaps, err)
		}
		want := "error: the gadfly plugin is not at 3.2.0: pi has 3.1.0\nfix: gadfly update --plugins\n"
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	})
	t.Run("a harness without the plugin is passed over", func(t *testing.T) {
		d := standin.Only(t)
		d.Add("claude", claude("3.2.0"))
		d.Add("codex", standin.Answer{Stdout: `{"installed":[],"available":[]}`})
		d.Add("pi", pi("/home/u/gadfly"))
		out, gaps, err := doctor(t, release, "", row)
		if err != nil || gaps != 0 || !strings.HasSuffix(out, "(claude)\n") {
			t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
		}
	})
	t.Run("only the user's own plugins count", func(t *testing.T) {
		d := standin.Only(t)
		// Claude Code lists a plugin once for each project that has it. Pi lists the working folder's packages
		// under their own heading.
		d.Add("claude", standin.Answer{Stdout: `[
			{"id":"gadfly@gadfly","version":"3.0.0","scope":"local","projectPath":"/some/project"},
			{"id":"gadfly@gadfly","version":"3.0.0","scope":"project","projectPath":"/another"},
			{"id":"gadfly@gadfly","version":"3.2.0","scope":"user"}]`})
		d.Add("pi", standin.Answer{Stdout: "User packages:\n  git:github.com/secondshift-labs/gadfly@v3.2.0\n\nProject packages:\n  git:github.com/secondshift-labs/gadfly@v2.0.0\n"})
		out, gaps, err := doctor(t, release, "", row)
		if err != nil || gaps != 0 || !strings.HasSuffix(out, "(claude, pi)\n") {
			t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
		}
		// A plugin that only a project has is not the user's, so the harness is passed over.
		d = standin.Only(t)
		d.Add("claude", standin.Answer{Stdout: `[{"id":"gadfly@gadfly","version":"3.0.0","scope":"project"}]`})
		d.Add("pi", standin.Answer{Stdout: "Project packages:\n  git:github.com/secondshift-labs/gadfly@v2.0.0\n"})
		out, gaps, err = doctor(t, release, "", row)
		if err != nil || gaps != 1 || !strings.Contains(out, "error: no harness on PATH has the gadfly plugin\n") {
			t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
		}
	})
	t.Run("no harness has the plugin", func(t *testing.T) {
		d := standin.Only(t)
		d.Add("claude", standin.Answer{Stdout: `[]`})
		out, gaps, err := doctor(t, release, "", row)
		if err != nil || gaps != 1 || !strings.Contains(out, "error: no harness on PATH has the gadfly plugin\n") {
			t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
		}
	})
	t.Run("a harness that fails is a fault", func(t *testing.T) {
		d := standin.Only(t)
		d.Add("claude", standin.Answer{Stderr: "boom\n", Status: 1})
		_, _, err := doctor(t, release, "", row)
		var fault *Fault
		if !errors.As(err, &fault) || !strings.Contains(fault.Msg, "`claude plugin list --json` exited with status 1") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a build from a clone is skipped", func(t *testing.T) {
		standin.Only(t)
		out, gaps, err := doctor(t, env(), "", row)
		if err != nil || gaps != 0 || !strings.HasPrefix(out, "skip  plugin-version") {
			t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
		}
	})
}

func TestIsRelease(t *testing.T) {
	for version, want := range map[string]bool{
		"3.2.0": true, "10.0.12": true,
		"v3.2.0": false, "v3.1.0-4-gabc1234": false, "3.2.0-dirty": false, "dev": false, "": false, "3.2": false,
	} {
		if got := IsRelease(version); got != want {
			t.Errorf("IsRelease(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestTheSettingsRow(t *testing.T) {
	row := []Check{Checks[slices.IndexFunc(Checks, func(c Check) bool { return c.ID == "settings" })]}
	// machineWith gives a home folder that holds a settings file with the text, and the variables.
	machineWith := func(t *testing.T, file string, set map[string]string) Env {
		t.Helper()
		home := t.TempDir()
		e := env()
		e.Settings = settings.Env{Home: home, Lookup: func(name string) (string, bool) {
			v, ok := set[name]
			return v, ok
		}}
		if file != "" {
			path := settings.FilePath(e.Settings)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	for name, c := range map[string]struct {
		file string
		set  map[string]string
		want string
	}{
		"no file":     {"", nil, "ok    settings  the settings can be read and every key is known (no file)\n"},
		"a good file": {`{"batch": {"max": 2}}`, nil, "ok    settings  the settings can be read and every key is known\n"},
		"not JSON": {`{"batch": `, nil,
			"is not one JSON object: unexpected EOF\nfix: mend @FILE@, or move it away and run `gadfly settings init`\n"},
		"a key that the table lacks": {`{"futureKey": 1, "batch": {"later": 2}}`, nil,
			"error: the settings file @FILE@ holds a key that this gadfly does not know: batch.later, futureKey\nfix: gadfly settings unset batch.later\n"},
		"a value that fails its check": {`{"batch": {"max": 0}}`, nil,
			"error: the setting batch.max from the settings file @FILE@ is not valid: must be at least 1\nfix: gadfly settings set batch.max <value>, or gadfly settings unset batch.max\n"},
		// The key to mend is the one that was set, and the fix names it.
		"a limit that is too low for the built-in values": {`{"bot": {"precheckSeconds": 30}}`, nil,
			"error: the setting bot.precheckSeconds from the settings file @FILE@ is not valid: sweep.checkSeconds (45) must be below bot.precheckSeconds (30)\nfix: gadfly settings set bot.precheckSeconds <value>, or gadfly settings unset bot.precheckSeconds\n"},
		"a variable that fails its check": {"", map[string]string{"GITHUB_ORGS": "bad/org"},
			"error: the setting orgs from the variable GITHUB_ORGS is not valid: \"bad/org\" is not letters, digits and dashes only\nfix: give the variable GITHUB_ORGS a valid value, or unset it\n"},
	} {
		t.Run(name, func(t *testing.T) {
			e := machineWith(t, c.file, c.set)
			out, gaps, err := doctor(t, e, "", row)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.ReplaceAll(c.want, "@FILE@", settings.FilePath(e.Settings))
			if !strings.HasSuffix(out, want) {
				t.Errorf("output %q, want it to end with %q", out, want)
			}
			if wantGap := strings.Contains(c.want, "fix: "); (gaps == 1) != wantGap {
				t.Errorf("gaps = %d, want a gap: %v", gaps, wantGap)
			}
		})
	}
}

func TestTheOrgsRow(t *testing.T) {
	row := func(id string) Check {
		return Checks[slices.IndexFunc(Checks, func(c Check) bool { return c.ID == id })]
	}
	orgs := []Check{row("orgs")}
	// With a list, the row names it.
	out, gaps, err := doctor(t, env(), "", orgs)
	if err != nil || gaps != 0 || out != "ok    orgs  the queue has organizations to search (acme)\n" {
		t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
	}
	// With none, the queue cannot search: a gap for the queue skill, for the bot, and for a run of every row.
	none := env()
	none.Settings = noSettings
	for _, target := range []string{"", Queue, Bot} {
		out, gaps, err = doctor(t, none, target, orgs)
		want := "gap   orgs  the queue has organizations to search\nerror: the setting orgs has no value, so the queue has no organization to search\nfix: gadfly settings set orgs <org>...\n"
		if err != nil || gaps != 1 || out != want {
			t.Errorf("--for %q: out %q, gaps %d, err %v", target, out, gaps, err)
		}
	}
	// The batch skill reads the queue only in a sweep, so for that skill it is a note and no gap.
	out, gaps, err = doctor(t, none, Batch, orgs)
	if err != nil || gaps != 0 || out != "note  orgs  the queue has organizations to search (none set, and a sweep needs them to read the queue)\n" {
		t.Errorf("--for the batch skill: out %q, gaps %d, err %v", out, gaps, err)
	}
	// A skill that does not read the queue does not get the row.
	if out, _, _ = doctor(t, none, Local, orgs); out != "" {
		t.Errorf("--for a skill that reads no queue: %q", out)
	}
	// A list from the settings file is a list for every reader: the queue skill and the sweep both read the
	// queue from gadfly queue, which reads the setting.
	filed := env()
	filed.Settings = settings.Env{Home: t.TempDir()}
	path := settings.FilePath(filed.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"orgs": ["acme", "acme-internal"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{Bot, Batch, Queue, ""} {
		if out, gaps, err = doctor(t, filed, target, orgs); err != nil || gaps != 0 || out != "ok    orgs  the queue has organizations to search (acme, acme-internal)\n" {
			t.Errorf("from the file, --for %q: out %q, gaps %d, err %v", target, out, gaps, err)
		}
	}
	// From the variable, the list is there for every reader.
	for _, target := range []string{Bot, Batch, Queue, ""} {
		if out, gaps, err = doctor(t, env(), target, orgs); err != nil || gaps != 0 || out != "ok    orgs  the queue has organizations to search (acme)\n" {
			t.Errorf("from the variable, --for %q: out %q, gaps %d, err %v", target, out, gaps, err)
		}
	}
	// Settings that cannot be read are the settings row's gap, and this row waits for it.
	if err := os.WriteFile(path, []byte(`{"orgs": `), 0o644); err != nil {
		t.Fatal(err)
	}
	out, gaps, err = doctor(t, filed, Queue, []Check{row("settings"), row("flavor"), row("orgs")})
	if err != nil || gaps != 1 || !strings.Contains(out, "skip  flavor    the flavor in effect can be used (needs settings)\n") ||
		!strings.Contains(out, "skip  orgs      the queue has organizations to search (needs flavor)\n") {
		t.Errorf("with settings that cannot be read: out %q, gaps %d, err %v", out, gaps, err)
	}
}

// flavorMachine is a machine whose settings choose a flavor through the variable, with the flavor code wired
// in as the command line wires it. files holds the flavor folder's files, by their path in it.
func flavorMachine(t *testing.T, files map[string]string) (Env, string) {
	t.Helper()
	home, dir := t.TempDir(), filepath.Join(t.TempDir(), "acme")
	for name, text := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	version := shipped.PluginVersion()
	vars := map[string]string{"GADFLY_FLAVOR": dir, "XDG_CONFIG_HOME": filepath.Join(home, "config")}
	e := Env{Run: proc.OS{}, Version: version, PluginVersion: version, Settings: settings.Env{
		Home: home, Lookup: func(name string) (string, bool) { v, set := vars[name]; return v, set },
		Flavor: flavor.SettingsDefaults(flavor.Major(version)),
	}}
	return e, dir
}

func TestTheFlavorRow(t *testing.T) {
	rows := func() []Check {
		var out []Check
		for _, c := range Checks {
			if c.ID == "settings" || c.ID == "flavor" || c.ID == "orgs" {
				out = append(out, c)
			}
		}
		return out
	}()
	major := flavor.Major(shipped.PluginVersion())
	top := "---\nname: acme\nsupports: " + major + "\n---\n"
	// A flavor that can be used, whose defaults give the queue its organizations.
	e, _ := flavorMachine(t, map[string]string{"gadfly-flavor.md": top, "defaults.json": `{"orgs": ["acme"]}`})
	out, gaps, err := doctor(t, e, Queue, rows)
	want := "ok    settings  the settings can be read and every key is known (no file)\n" +
		"ok    flavor    the flavor in effect can be used (acme on default)\n" +
		"ok    orgs      the queue has organizations to search (acme)\n"
	if err != nil || gaps != 0 || out != want {
		t.Errorf("a flavor that can be used: gaps %d, err %v\n%s\nwant\n%s", gaps, err, out, want)
	}
	// A flavor that supports another major version cannot be used. It is this row's gap, with the file's
	// name. The settings row judges the file and the variables alone, and the row behind this one waits.
	e, dir := flavorMachine(t, map[string]string{"gadfly-flavor.md": "---\nname: acme\nsupports: 0\n---\n"})
	out, gaps, err = doctor(t, e, Queue, rows)
	// A variable chose the flavor, and it wins over the settings file, so the fix names the variable: the
	// file's key would turn nothing off.
	if err != nil || gaps != 1 || !strings.HasPrefix(out, "ok    settings  ") ||
		!strings.Contains(out, "gap   flavor    the flavor in effect can be used\nerror: "+filepath.Join(dir, "gadfly-flavor.md")+": supports gadfly 0, and this is gadfly "+major+"\nfix: mend that file, or change the variable GADFLY_FLAVOR, which chose the flavor: set and empty, it turns the flavor off\n") ||
		!strings.HasSuffix(out, "skip  orgs      the queue has organizations to search (needs flavor)\n") {
		t.Errorf("a flavor of another major version: gaps %d, err %v\n%s", gaps, err, out)
	}
	// Where the settings file chose the flavor, the fix is the command that removes the key.
	filed := Env{Run: proc.OS{}, Version: e.Version, PluginVersion: e.PluginVersion, Settings: settings.Env{
		Home: e.Settings.Home, Lookup: func(name string) (string, bool) {
			return filepath.Join(e.Settings.Home, "config"), name == "XDG_CONFIG_HOME"
		}, Flavor: e.Settings.Flavor,
	}}
	path := settings.FilePath(filed.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"flavor": "`+dir+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, err = doctor(t, filed, Queue, rows); err != nil || !strings.Contains(out, "\nfix: mend that file, or turn the flavor off with `gadfly settings unset flavor`\n") {
		t.Errorf("a flavor from the settings file: err %v\n%s", err, out)
	}
	// A default of the flavor that is no value of its key is the flavor's fault, and this row's gap: the
	// settings row judges the file and the variables alone.
	e, dir = flavorMachine(t, map[string]string{"gadfly-flavor.md": top, "defaults.json": `{"batch": {"max": 0}}`})
	out, gaps, err = doctor(t, e, Queue, rows)
	if err != nil || gaps != 1 || !strings.HasPrefix(out, "ok    settings  ") ||
		!strings.Contains(out, "gap   flavor    the flavor in effect can be used\nerror: "+filepath.Join(dir, "defaults.json")+": gives batch.max a value that is not valid: must be at least 1\n") {
		t.Errorf("a default that is no value: gaps %d, err %v\n%s", gaps, err, out)
	}
	// An override that is behind is a note: a review still runs with it.
	e, _ = flavorMachine(t, map[string]string{"gadfly-flavor.md": top,
		"overrides/core/lenses/security.md": "---\nname: security\nreplaces: core/lenses/security.md\nreplaces-sha256: 0000\nreplaces-version: 1.0.0\n---\n\nOurs.\n"})
	out, gaps, err = doctor(t, e, Local, rows)
	if err != nil || gaps != 0 || !strings.Contains(out, "note  flavor    the flavor in effect can be used (acme on default; 1 override is behind, and `gadfly flavor check` shows each)\n") {
		t.Errorf("an override that is behind: gaps %d, err %v\n%s", gaps, err, out)
	}
	// What a shared flavor gives that this machine or this gadfly does not take is this row's to say, and no
	// gap of the settings row: `gadfly settings unset` removes nothing that a flavor gives. A word that
	// only a newer gadfly knows is a note. A folder that the machine lacks is a note for a target that
	// does not read that setting: a machine that only reviews has no gap for the bot's folder.
	e, dir = flavorMachine(t, map[string]string{"gadfly-flavor.md": top,
		"defaults.json": `{"bot": {"projectFolder": "/a/folder/that/is/not/there"}, "update": {"attestation": "a-later-word"}, "lensModels": {"a-later-harness": {"default": "m"}, "claude": {"default": "acme-model"}}}`})
	file := filepath.Join(dir, "defaults.json")
	refused := "the setting bot.projectFolder from the flavor acme is not valid: \"/a/folder/that/is/not/there\" is not a folder"
	out, gaps, err = doctor(t, e, Local, rows)
	wantNote := "note  flavor    the flavor in effect can be used (acme on default; " +
		file + " gives lensModels the harness a-later-harness, which this gadfly does not know; " +
		file + " gives update.attestation \"a-later-word\", which this gadfly does not know; " +
		refused + ", and `gadfly settings set bot.projectFolder <value>` gives this machine a value of its own)\n"
	if err != nil || gaps != 0 || !strings.HasPrefix(out, "ok    settings  ") || !strings.Contains(out, wantNote) {
		t.Errorf("defaults that this machine does not take: gaps %d, err %v\n%s\nwant the line\n%s", gaps, err, out, wantNote)
	}
	// For the bot, which reads that setting, and for a run of every row, it is a gap: the bot's commands
	// stop on it. The fix is a value of the machine's own.
	wantGap := "gap   flavor    the flavor in effect can be used\nerror: " + refused +
		"\nfix: gadfly settings set bot.projectFolder <value>, which gives this machine a value of its own, or mend the flavor's defaults.json\n"
	for _, target := range []string{Bot, ""} {
		if out, gaps, err = doctor(t, e, target, rows); err != nil || gaps == 0 || !strings.Contains(out, wantGap) {
			t.Errorf("for the target %q: gaps %d, err %v\n%s\nwant\n%s", target, gaps, err, out, wantGap)
		}
	}
	// A value of the machine's own goes before the flavor's, and then nothing is said of that key.
	if _, _, err := settings.Set(e.Settings, "bot.projectFolder", []string{e.Settings.Home}); err != nil {
		t.Fatal(err)
	}
	if out, _, err = doctor(t, e, Bot, rows); err != nil || strings.Contains(out, "bot.projectFolder") || !strings.Contains(out, "note  flavor    ") {
		t.Errorf("with the machine's own folder: err %v\n%s", err, out)
	}
	// A flavor's value that puts settings in the wrong order is said once, though it breaks two pairs and
	// each setting of a pair fails. The fix names the setting that the error names.
	e, _ = flavorMachine(t, map[string]string{"gadfly-flavor.md": top, "defaults.json": `{"bot": {"precheckSeconds": 40}}`})
	out, gaps, err = doctor(t, e, Bot, rows)
	order := "error: the setting bot.precheckSeconds from the flavor acme is not valid: sweep.checkSeconds (45) must be below bot.precheckSeconds (40)\n" +
		"fix: gadfly settings set bot.precheckSeconds <value>, which gives this machine a value of its own, or mend the flavor's defaults.json\n"
	if err != nil || !strings.Contains(out, "gap   flavor    the flavor in effect can be used\n"+order) || strings.Count(out, "must be below") != 1 {
		t.Errorf("two settings in the wrong order: gaps %d, err %v\n%s", gaps, err, out)
	}
	if out, gaps, err = doctor(t, e, Local, rows); err != nil || gaps != 0 || strings.Count(out, "must be below") != 1 || !strings.Contains(out, "`gadfly settings set bot.precheckSeconds <value>` gives this machine") {
		t.Errorf("two settings in the wrong order, for a review: gaps %d, err %v\n%s", gaps, err, out)
	}
	// The batch skill reads sweep.checkSeconds, and that read fails on the flavor's value, though the
	// error names the bot's setting as the one to mend. So it is a gap for the batch skill too: its
	// commands stop on it.
	if out, _, err = doctor(t, e, Batch, rows); err != nil || !strings.Contains(out, "gap   flavor    the flavor in effect can be used\n"+order) {
		t.Errorf("two settings in the wrong order, for the batch skill: err %v\n%s", err, out)
	}
	// With no flavor chosen the row says so.
	if out, gaps, err = doctor(t, env(), Local, rows); err != nil || gaps != 0 || !strings.Contains(out, "ok    flavor    the flavor in effect can be used (default)\n") {
		t.Errorf("no flavor: gaps %d, err %v\n%s", gaps, err, out)
	}
}

func TestTheSweepLockRow(t *testing.T) {
	row := []Check{Checks[slices.IndexFunc(Checks, func(c Check) bool { return c.ID == "sweep-lock" })]}
	home := t.TempDir()
	e := env()
	e.Settings = settings.Env{Home: home}
	// The folder is not there yet. The first sweep makes it, so the folder above it is the one that counts.
	out, gaps, err := doctor(t, e, "", row)
	if err != nil || gaps != 0 || out != "ok    sweep-lock  the folder of the sweep's lock can be written\n" {
		t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
	}
	dir := settings.BatchStateDir(e.Settings)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, gaps, err = doctor(t, e, "", row); err != nil || gaps != 0 {
		t.Errorf("a folder that is there: out %q, gaps %d, err %v", out, gaps, err)
	}
	// What is in the way of the folder is a gap, although the thing itself can be written: a file where the
	// folder has to be, a file above it, and a link that leads nowhere.
	for name, block := range map[string]func(t *testing.T, state string){
		"the folder is a file": func(t *testing.T, state string) {
			if err := os.MkdirAll(state, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(state, "gadfly-review-batch"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a folder above it is a file": func(t *testing.T, state string) {
			if err := os.MkdirAll(filepath.Dir(state), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(state, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"the folder is a link that leads nowhere": func(t *testing.T, state string) {
			if err := os.MkdirAll(state, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(state, "gone"), filepath.Join(state, "gadfly-review-batch")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			blocked := env()
			blocked.Settings = settings.Env{Home: t.TempDir()}
			lockDir := settings.BatchStateDir(blocked.Settings)
			block(t, filepath.Dir(lockDir))
			out, gaps, err := doctor(t, blocked, "", row)
			if err != nil || gaps != 1 || !strings.Contains(out, "so a sweep and an update cannot take their lock in "+lockDir) {
				t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
			}
			// The row is right about it: the folder cannot be made.
			if err := os.MkdirAll(lockDir, 0o755); err == nil {
				t.Error("the folder could be made after all, so the fixture blocks nothing")
			}
		})
	}
	if os.Geteuid() == 0 {
		t.Skip("a folder that cannot be written does not stop the root user")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	out, gaps, err = doctor(t, e, "", row)
	want := "error: the folder " + dir + " cannot be written, so a sweep and an update cannot take their lock in " + dir + "\nfix: make " + dir + " a folder that you can write\n"
	if err != nil || gaps != 1 || !strings.HasSuffix(out, want) {
		t.Errorf("out %q, gaps %d, err %v", out, gaps, err)
	}
}

func TestTheCloneRootsRow(t *testing.T) {
	row := []Check{Checks[slices.IndexFunc(Checks, func(c Check) bool { return c.ID == "clone-roots" })]}
	// Only the batch skill looks for a clone, so only it has the row.
	if out, _, _ := doctor(t, env(), Queue, row); out != "" {
		t.Errorf("--for the queue skill has the row:\n%s", out)
	}
	there := t.TempDir()
	with := func(value string) Env {
		e := env()
		e.Settings = settings.Env{Home: there, Lookup: func(name string) (string, bool) {
			if name == "GADFLY_CLONE_ROOT" {
				return value, true
			}
			return "", false
		}}
		return e
	}
	for name, c := range map[string]struct {
		value string
		want  string
		gaps  int
	}{
		"each folder is there": {there + ":" + there, "ok    clone-roots  each folder of local clones is there (" + there + ", " + there + ")\n", 0},
		// A leading ~ is the home folder, and a relative entry is taken from where a batch starts.
		"the home folder and a relative one": {"~:code", "ok    clone-roots  each folder of local clones is there (~, code)\n", 0},
		"one folder is not there": {there + ":" + filepath.Join(there, "gone"),
			"gap   clone-roots  each folder of local clones is there\nerror: the clone folder " + filepath.Join(there, "gone") + ", which the setting cloneRoots names, is not there\nfix: gadfly settings set cloneRoots <folder>...\n", 1},
	} {
		out, gaps, err := doctor(t, with(c.value), Batch, row)
		if err != nil || gaps != c.gaps || out != c.want {
			t.Errorf("%s: out %q, gaps %d, err %v; want %q", name, out, gaps, err, c.want)
		}
	}
	// A file where a folder is named is not a folder of clones.
	file := filepath.Join(there, "a-file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, gaps, _ := doctor(t, with(file), Batch, row); gaps != 1 || !strings.Contains(out, "the clone folder "+file) {
		t.Errorf("a file: out %q, gaps %d", out, gaps)
	}
}
