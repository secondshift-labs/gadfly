package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The flavor commands. internal/flavor holds the tests of each rule of a flavor. These run the commands as
// a review skill and a person run them, with this repository as the plugin's folder: its core folder holds
// the same files as the copy that the binary carries.

// repoRoot is this repository, which is the plugin's folder.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// sumOf is the SHA-256 of a file of this repository, as an override records it.
func sumOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// flavorFolder writes a flavor's folder and returns it. files holds each file by its path in the folder. A
// top file is written when files holds none.
func flavorFolder(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if _, has := files["gadfly-flavor.md"]; !has {
		files["gadfly-flavor.md"] = "---\nname: " + name + "\nsupports: " + majorOfPlugin() + "\n---\n\n# " + name + "\n"
	}
	for path, text := range files {
		file := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func majorOfPlugin() string {
	major, _, _ := strings.Cut(shipped.PluginVersion(), ".")
	return major
}

// flavorDeps is a machine whose variable GADFLY_FLAVOR names a flavor, with a gadfly at the plugin's version.
func flavorDeps(t *testing.T, chosen string) Deps {
	t.Helper()
	deps := settingsMachine(t, "", map[string]string{"GADFLY_FLAVOR": chosen})
	deps.Version, deps.PluginVersion = shipped.PluginVersion(), shipped.PluginVersion()
	return deps
}

// override is the text of an override of a default file, with its record.
func override(t *testing.T, path, sum, body string) string {
	t.Helper()
	return "---\nname: security\nreplaces: " + path + "\nreplaces-sha256: " + sum + "\nreplaces-version: " + shipped.PluginVersion() + "\n---\n\n" + body
}

func TestMethodResolveWithTheDefaultFlavorAlonePrintsThePluginsFolderAndWritesNothing(t *testing.T) {
	standin.Only(t)
	root := repoRoot(t)
	version := shipped.PluginVersion()
	for name, deps := range map[string]Deps{
		"no flavor set": func() Deps {
			d := settingsMachine(t, "", nil)
			d.Version, d.PluginVersion = version, version
			return d
		}(),
		// A variable that is set and empty turns the flavor off, whatever the settings file says.
		"the variable set and empty": func() Deps {
			d := settingsMachine(t, `{"flavor": "/a/folder/that/is/not/there"}`, map[string]string{"GADFLY_FLAVOR": ""})
			d.Version, d.PluginVersion = version, version
			return d
		}(),
	} {
		out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root, "--harness", "claude")
		want := "flavor: default\ncore: " + filepath.Join(root, "core") + "\nrouting.dispatchOn: pr, pre-push\ncoverage: flavor: default\ncoverage: gadfly: " + version + "\n"
		if status != 0 || errOut != "" || out != want {
			t.Errorf("%s: status %d, stderr %q\n%s\nwant\n%s", name, status, errOut, out, want)
		}
		// The command writes nothing. The look for a newer release that follows it keeps its one file.
		var written []string
		_ = filepath.WalkDir(filepath.Join(deps.Home, ".local"), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				written = append(written, strings.TrimPrefix(path, deps.Home+string(filepath.Separator)))
			}
			return nil
		})
		if len(written) > 1 || (len(written) == 1 && written[0] != filepath.Join(".local", "state", "gadfly", "update.json")) {
			t.Errorf("%s: written under the state folder: %q", name, written)
		}
	}
	// A gadfly at another version than the plugin says so in a line that Coverage copies.
	deps := settingsMachine(t, "", nil)
	deps.Version, deps.PluginVersion = "9.9.9", version
	if out, _, status := gadfly(t, deps, "method", "resolve", "--root", root); status != 0 ||
		!strings.HasSuffix(out, "coverage: gadfly: 9.9.9\ncoverage: warning: the plugin is at "+version+" and gadfly is at 9.9.9\n") {
		t.Errorf("another version: status %d\n%s", status, out)
	}
	// It takes the plugin's folder, and a harness that it knows.
	for _, args := range [][]string{{"method", "resolve"}, {"method", "resolve", "--root", root, "--harness", "vim"}, {"method", "resolve", "--root", root, "extra"}} {
		if out, _, status := gadfly(t, deps, args...); status != 2 || out != "" {
			t.Errorf("gadfly %q: status %d, stdout %q, want 2", args, status, out)
		}
	}
}

func TestMethodResolvePrintsTheRiskRulesFolderOnlyWhereSomethingSetsIt(t *testing.T) {
	standin.Only(t)
	root := repoRoot(t)
	version := shipped.PluginVersion()
	chosen := flavorFolder(t, "acme", map[string]string{"defaults.json": `{"riskRulesDir": "policy/risk", "risk": {"verdict": "off"}}`})
	deps := flavorDeps(t, chosen)
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 || errOut != "" || !strings.Contains(out, "\nriskRulesDir: policy/risk\nrisk.verdict: off\ncoverage: ") {
		t.Errorf("a flavor's folder and verdict: status %d, stderr %q\n%s", status, errOut, out)
	}
	plain := settingsMachine(t, "", nil)
	plain.Version, plain.PluginVersion = version, version
	if out, _, status := gadfly(t, plain, "method", "resolve", "--root", root); status != 0 || strings.Contains(out, "riskRulesDir") || strings.Contains(out, "risk.verdict") {
		t.Errorf("the built-in folder is printed: status %d\n%s", status, out)
	}
}

func TestMethodResolveWithAFlavorWritesTheFolderThatTheReviewReads(t *testing.T) {
	standin.Only(t)
	root := repoRoot(t)
	version := shipped.PluginVersion()
	chosen := flavorFolder(t, "acme", map[string]string{
		"lenses/supply-chain.md":            "---\nname: supply-chain\nwhen: a dependency changes\nrequired: false\nmodel-tier: default\n---\n\nThe team's own lens.\n",
		"overrides/core/lenses/security.md": override(t, "core/lenses/security.md", sumOf(t, "core/lenses/security.md"), "The team's security lens.\n"),
		"defaults.json":                     `{"lensModels": {"claude": {"second-opinion": "claude-acme-1"}}, "orgs": ["acme"], "routing": {"dispatchOn": []}}`,
	})
	deps := flavorDeps(t, chosen)
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root, "--harness", "claude")
	if status != 0 || errOut != "" {
		t.Fatalf("status %d, stderr %q\n%s", status, errOut, out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	resolved := filepath.Join(deps.Home, ".local", "state", "gadfly", "resolved")
	if len(lines) != 7 || lines[0] != "flavor: acme on default" || !strings.HasPrefix(lines[1], "core: "+resolved+string(filepath.Separator)) || !strings.HasSuffix(lines[1], "/core") ||
		lines[2] != "model.second-opinion: claude-acme-1" || lines[3] != "routing.dispatchOn: none" || lines[4] != "coverage: flavor: acme on default" ||
		lines[5] != "coverage: override: core/lenses/security.md by acme (current)" || lines[6] != "coverage: gadfly: "+version {
		t.Fatalf("the lines:\n%s", out)
	}
	core := strings.TrimPrefix(lines[1], "core: ")
	// The override stands in the place of the file that it replaces, the added lens is in its slot's folder,
	// and a file that no flavor touches is the plugin's own.
	for file, want := range map[string]string{
		"lenses/security.md":     "The team's security lens.\n",
		"lenses/supply-chain.md": "The team's own lens.\n",
	} {
		if text, err := os.ReadFile(filepath.Join(core, file)); err != nil || !strings.HasSuffix(string(text), want) {
			t.Errorf("%s = %q, %v, want it to end with %q", file, text, err, want)
		}
	}
	own, _ := os.ReadFile(filepath.Join(root, "core", "references", "slots.md"))
	if text, err := os.ReadFile(filepath.Join(core, "references", "slots.md")); err != nil || string(text) != string(own) {
		t.Errorf("references/slots.md is not the plugin's own: %v", err)
	}
	// The manifest lists each file with its slot and where it came from, which is what a skill reads where
	// it lists a folder.
	var manifest struct {
		Files []struct{ Path, Slot, From string }
	}
	text, err := os.ReadFile(filepath.Join(filepath.Dir(core), "manifest.json"))
	if err != nil || json.Unmarshal(text, &manifest) != nil {
		t.Fatalf("the manifest: %v\n%s", err, text)
	}
	from := map[string]string{}
	for _, f := range manifest.Files {
		from[f.Path] = f.Slot + " from " + f.From
	}
	if from["core/lenses/security.md"] != "lenses from acme" || from["core/lenses/supply-chain.md"] != "lenses from acme" || from["core/lenses/correctness.md"] != "lenses from default" {
		t.Errorf("the manifest's files: %v", from)
	}

	// The model of a tier is printed for the harness that it is set for, and for no other.
	for _, harness := range [][]string{nil, {"--harness", "pi"}, {"--harness", "codex"}} {
		if out, _, status := gadfly(t, deps, append([]string{"method", "resolve", "--root", root}, harness...)...); status != 0 || strings.Contains(out, "model.") {
			t.Errorf("with %q: status %d\n%s", harness, status, out)
		}
	}
	// A second resolve finds the folder there, and names the same one.
	if again, _, _ := gadfly(t, deps, "method", "resolve", "--root", root, "--harness", "claude"); again != out {
		t.Errorf("a second resolve printed\n%s\nwant\n%s", again, out)
	}
	// `gadfly flavor resolve` builds the folder from the binary's own copy of the default flavor's files. It
	// is the same folder, because the two copies hold the same files: a review that cannot write finds what
	// was written ahead of time.
	ahead := flavorDeps(t, chosen)
	aheadOut, errOut, status := gadfly(t, ahead, "flavor", "resolve")
	id := filepath.Base(filepath.Dir(core))
	if want := "flavor: acme on default\nresolved: " + filepath.Join(ahead.Home, ".local", "state", "gadfly", "resolved", id) + "\n"; status != 0 || errOut != "" || aheadOut != want {
		t.Errorf("flavor resolve: status %d, stderr %q\n%s\nwant\n%s", status, errOut, aheadOut, want)
	}
	// With the default flavor alone it writes nothing, and says so.
	none := settingsMachine(t, "", nil)
	if out, _, status := gadfly(t, none, "flavor", "resolve"); status != 0 || !strings.HasPrefix(out, "flavor: default\nnothing to write") {
		t.Errorf("flavor resolve with no flavor: status %d\n%s", status, out)
	}
	// The flavor's defaults reach every command that reads a setting, and the settings say where from.
	if out, _, status := gadfly(t, deps, "settings"); status != 0 || !strings.Contains(out, "flavor acme") || !strings.Contains(out, "acme") {
		t.Errorf("gadfly settings: status %d\n%s", status, out)
	}
	var shown map[string]struct{ Source string }
	jsonOut, _, _ := gadfly(t, deps, "settings", "--format", "json")
	if err := json.Unmarshal([]byte(jsonOut), &shown); err != nil || shown["orgs"].Source != "flavor acme" || shown["lensModels"].Source != "flavor acme" || shown["flavor"].Source != "variable" {
		t.Errorf("the sources: %v, orgs %+v, lensModels %+v, flavor %+v", err, shown["orgs"], shown["lensModels"], shown["flavor"])
	}
}

func TestTheRoutingScriptReadsTheLensesInEffect(t *testing.T) {
	// The routing step hands the script `--lenses <core>/lenses`. With a flavor that overrides a lens, the
	// script then routes by the override's own rules, and not by the default lens that it replaced.
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not on PATH")
	}
	standin.Only(t, "python3", "git")
	root := repoRoot(t)
	// The team's security lens joins a review of the ledger, which the default lens has no rule for.
	lens := "---\nname: Security\nwhen: the ledger changes\nrequired: false\nmodel-tier: default\npath-patterns:\n  - '^ledger/'\n" +
		"replaces: core/lenses/security.md\nreplaces-sha256: " + sumOf(t, "core/lenses/security.md") + "\nreplaces-version: " + shipped.PluginVersion() + "\n---\n\nThe team's security lens.\n"
	deps := flavorDeps(t, flavorFolder(t, "acme", map[string]string{"overrides/core/lenses/security.md": lens}))
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}
	core := ""
	for _, line := range strings.Split(out, "\n") {
		if rest, found := strings.CutPrefix(line, "core: "); found {
			core = rest
		}
	}
	route := func(lenses string) string {
		t.Helper()
		cmd := exec.Command("python3", filepath.Join(root, "core", "scripts", "route.py"), "--lenses", lenses, "--numstat", "-", "--line")
		cmd.Stdin = strings.NewReader("3\t1\tledger/entry.go\n")
		// The script reads the working folder for workspace manifests. An empty one has none.
		cmd.Dir = t.TempDir()
		line, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("route.py: %v\n%s", err, line)
		}
		return string(line)
	}
	if line := route(filepath.Join(core, "lenses")); !strings.Contains(line, "security (path)") {
		t.Errorf("with the lenses in effect, the script printed %q, want the team's lens selected by its path rule", line)
	}
	if line := route(filepath.Join(root, "core", "lenses")); strings.Contains(line, "security") {
		t.Errorf("with the default lenses, the script printed %q, want no security lens", line)
	}
}

func TestAFlavorThatCannotBeUsedStopsTheReviewAndNamesItsFile(t *testing.T) {
	standin.Only(t)
	root := repoRoot(t)
	// Each fault exits 3, and its line names the file at fault.
	for name, c := range map[string]struct {
		files map[string]string
		file  string
		says  string
	}{
		"no top file":                        {map[string]string{"gadfly-flavor.md": "", "notes.md": "x"}, "", "has no frontmatter"},
		"another major version":              {map[string]string{"gadfly-flavor.md": "---\nname: acme\nsupports: 0\n---\n"}, "gadfly-flavor.md", "supports gadfly 0, and this is gadfly " + majorOfPlugin()},
		"an override with no record":         {map[string]string{"overrides/core/lenses/security.md": "Ours.\n"}, "overrides/core/lenses/security.md", "records no `replaces`"},
		"a file with a default file's name":  {map[string]string{"lenses/security.md": "Ours.\n"}, "lenses/security.md", "has the name of a file of the default flavor"},
		"a default that a flavor cannot set": {map[string]string{"defaults.json": `{"update": {"version": "1.2.3"}}`}, "defaults.json", "which a flavor cannot default"},
	} {
		chosen := flavorFolder(t, "acme", c.files)
		deps := flavorDeps(t, chosen)
		out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
		// The defaults are read by the settings, so their fault comes from there, and stops the same way.
		if status != 3 || out != "" || !strings.Contains(errOut, filepath.Join(chosen, filepath.FromSlash(c.file))) || !strings.Contains(errOut, c.says) {
			t.Errorf("%s: status %d, stdout %q, stderr %q", name, status, out, errOut)
		}
		if _, err := os.Stat(filepath.Join(deps.Home, ".local", "state", "gadfly", "resolved")); err == nil {
			t.Errorf("%s: a folder was written", name)
		}
	}
	// A folder that is not there is the settings' own refusal of the value.
	deps := flavorDeps(t, filepath.Join(t.TempDir(), "gone"))
	if _, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root); status != 3 || !strings.Contains(errOut, "the setting flavor from the variable GADFLY_FLAVOR is not valid") {
		t.Errorf("a folder that is not there: status %d, stderr %q", status, errOut)
	}

	// A plugin of another major version than gadfly is an install that went half way: status 1.
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "package.json"), []byte(`{"version": "0.9.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	deps = settingsMachine(t, "", nil)
	deps.Version, deps.PluginVersion = shipped.PluginVersion(), shipped.PluginVersion()
	want := "error: the plugin is at 0.9.0 and gadfly is at " + shipped.PluginVersion() + ", which are two major versions\nfix: gadfly update\n"
	if out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", other); status != 1 || out != "" || errOut != want {
		t.Errorf("two major versions: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// A folder that is no plugin has no version to read.
	if _, errOut, status := gadfly(t, deps, "method", "resolve", "--root", t.TempDir()); status != 3 || !strings.Contains(errOut, "package.json") {
		t.Errorf("a folder with no package.json: status %d, stderr %q", status, errOut)
	}

	// A resolved folder that is not there and cannot be written names the command that writes it ahead of
	// time. Codex's sandbox refuses such a write.
	chosen := flavorFolder(t, "acme", map[string]string{"lenses/supply-chain.md": "A lens.\n"})
	deps = flavorDeps(t, chosen)
	if err := os.WriteFile(filepath.Join(deps.Home, ".local"), []byte("in the way\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root); status != 3 || out != "" ||
		!strings.Contains(errOut, "is not there and cannot be written") ||
		!strings.HasSuffix(errOut, "fix: run `gadfly flavor resolve --root "+root+"` in a terminal, where the folder can be written\n") {
		t.Errorf("a folder that cannot be written: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// A root with a space or a quote in it is one word of that command, so that the line can be pasted.
	spaced := filepath.Join(t.TempDir(), "Application Support", "it's a plugin")
	if err := os.MkdirAll(filepath.Dir(spaced), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, spaced); err != nil {
		t.Fatal(err)
	}
	quoted := "'" + filepath.Dir(spaced) + `/it'\''s a plugin'`
	if _, errOut, status := gadfly(t, deps, "method", "resolve", "--root", spaced); status != 3 ||
		!strings.HasSuffix(errOut, "fix: run `gadfly flavor resolve --root "+quoted+"` in a terminal, where the folder can be written\n") {
		t.Errorf("a root with a space and a quote: status %d, stderr %q", status, errOut)
	}
	// Ahead of a review, with no plugin's folder to name, the fix is the plain command.
	if _, errOut, status := gadfly(t, deps, "flavor", "resolve"); status != 3 || !strings.HasSuffix(errOut, "fix: gadfly flavor resolve\n") {
		t.Errorf("flavor resolve with a folder that cannot be written: status %d, stderr %q", status, errOut)
	}
}

func TestFlavorResolveWithARootWritesTheFolderOfThatPluginsReview(t *testing.T) {
	standin.Only(t)
	// A plugin at another release than this gadfly: one of its flow steps differs from the binary's copy.
	// The folder's name comes from the files, so a review of that plugin looks for another folder than the
	// one that the binary's copy gives.
	root := repoRoot(t)
	plugin := t.TempDir()
	for _, name := range []string{"package.json"} {
		text, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(plugin, name), text, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(filepath.Join(plugin, "core"), os.DirFS(filepath.Join(root, "core"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugin, "core", "references", "slots.md"), []byte("The slots step of another release.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deps := flavorDeps(t, flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"}))
	folder := func(args ...string) string {
		t.Helper()
		out, errOut, status := gadfly(t, deps, args...)
		if status != 0 {
			t.Fatalf("gadfly %q: status %d, stderr %q", args, status, errOut)
		}
		for _, line := range strings.Split(out, "\n") {
			if rest, found := strings.CutPrefix(line, "resolved: "); found {
				return rest
			}
			if rest, found := strings.CutPrefix(line, "core: "); found {
				return filepath.Dir(rest)
			}
		}
		t.Fatalf("gadfly %q named no folder:\n%s", args, out)
		return ""
	}
	fromBinary := folder("flavor", "resolve")
	fromPlugin := folder("flavor", "resolve", "--root", plugin)
	if fromBinary == fromPlugin {
		t.Fatalf("both give %s, though the plugin's files differ", fromBinary)
	}
	// The review of that plugin reads the folder that the command with --root wrote, and writes nothing.
	if err := os.Chmod(filepath.Dir(fromPlugin), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(fromPlugin), 0o755) })
	if got := folder("method", "resolve", "--root", plugin); got != fromPlugin {
		t.Errorf("the review looks for %s, and --root wrote %s", got, fromPlugin)
	}
}

func TestFlavorPrintsTheChainAndCheckAndKeepHandleAnOverrideThatIsBehind(t *testing.T) {
	d := standin.Only(t)
	version := shipped.PluginVersion()
	org := flavorFolder(t, "org", map[string]string{"batch/abbrev.json": `{"widget": "wdg"}`})
	// The team's override recorded another hash than the file's: the default lens changed since.
	old := "---\nname: security\nreplaces: core/lenses/security.md\nreplaces-sha256: 0000\nreplaces-version: 1.0.0\n---\n\nThe team's security lens.\n"
	team := flavorFolder(t, "team", map[string]string{
		"gadfly-flavor.md":                  "---\nname: team\nsupports: " + majorOfPlugin() + "\nparent: " + org + "\n---\n",
		"overrides/core/lenses/security.md": old,
	})
	file := filepath.Join(team, "overrides", "core", "lenses", "security.md")
	deps := flavorDeps(t, team)

	out, errOut, status := gadfly(t, deps, "flavor")
	if want := "flavor: team on org on default\n  team  " + team + "\n  org   " + org + "\n"; status != 0 || errOut != "" || out != want {
		t.Errorf("gadfly flavor: status %d, stderr %q\n%s\nwant\n%s", status, errOut, out, want)
	}
	none := settingsMachine(t, "", nil)
	if out, _, status := gadfly(t, none, "flavor"); status != 0 || out != "flavor: default\n" {
		t.Errorf("gadfly flavor with none: status %d\n%s", status, out)
	}

	// gh gives the file as it was at the recorded version: the check shows how it changed since.
	present, err := os.ReadFile(filepath.Join(repoRoot(t), "core", "lenses", "security.md"))
	if err != nil {
		t.Fatal(err)
	}
	d.Add("gh", standin.Answer{When: []string{"api"}, Stdout: "a line that went\n" + string(present)})
	out, errOut, status = gadfly(t, deps, "flavor", "check")
	if status != 1 || errOut != "" || !strings.HasPrefix(out, "flavor: team on org on default\nbehind   core/lenses/security.md by team\n  gadfly's core/lenses/security.md changed from gadfly 1.0.0 to gadfly "+version+":\n    - a line that went\n") ||
		!strings.HasSuffix(out, "  compare "+file+" with it. Then run `gadfly flavor keep "+file+"` in the flavor's source.\n") {
		t.Errorf("flavor check, with the older file: status %d, stderr %q\n%s", status, errOut, out)
	}
	calls := d.Calls("gh")
	if len(calls) != 1 || strings.Join(calls[0], " ") != "api --hostname github.com -H Accept: application/vnd.github.raw repos/secondshift-labs/gadfly/contents/core/lenses/security.md?ref=v1.0.0" {
		t.Errorf("the calls to gh = %q", calls)
	}
	// When gh cannot fetch it, the check says so, names both versions, and shows the override against the
	// file as it is now.
	d = standin.Only(t)
	d.Add("gh", standin.Answer{Stderr: "gh: Not Found (HTTP 404)\n", Status: 1})
	out, _, status = gadfly(t, deps, "flavor", "check")
	if status != 1 || !strings.Contains(out, "changed since gadfly 1.0.0, and is now the file of gadfly "+version+".\n  the older file could not be read: ") ||
		!strings.Contains(out, "Not Found") || !strings.Contains(out, "(- the file, + the override):\n") || !strings.Contains(out, "    + The team's security lens.\n") {
		t.Errorf("flavor check, with no older file: status %d\n%s", status, out)
	}

	// keep writes the hash and the version of the file that the override replaces now, and nothing else.
	out, errOut, status = gadfly(t, deps, "flavor", "keep", file)
	sum := sumOf(t, "core/lenses/security.md")
	if want := "kept " + file + ": it replaces core/lenses/security.md of gadfly " + version + " (sha256 " + sum + ")\n"; status != 0 || errOut != "" || out != want {
		t.Errorf("flavor keep: status %d, stderr %q\n%s\nwant\n%s", status, errOut, out, want)
	}
	want := strings.Replace(strings.Replace(old, "replaces-sha256: 0000", "replaces-sha256: "+sum, 1), "replaces-version: 1.0.0", "replaces-version: "+version, 1)
	if text, _ := os.ReadFile(file); string(text) != want {
		t.Errorf("the override after keep:\n%s\nwant\n%s", text, want)
	}
	if out, _, status = gadfly(t, deps, "flavor", "check"); status != 0 || out != "flavor: team on org on default\ncurrent  core/lenses/security.md by team\n" {
		t.Errorf("flavor check after keep: status %d\n%s", status, out)
	}
	// keep takes one file, which is an override.
	if _, _, status := gadfly(t, deps, "flavor", "keep"); status != 2 {
		t.Errorf("flavor keep with no file: status %d, want 2", status)
	}
	if _, errOut, status := gadfly(t, deps, "flavor", "keep", filepath.Join(team, "gadfly-flavor.md")); status != 3 || !strings.Contains(errOut, "is no override") {
		t.Errorf("flavor keep of a file that is no override: status %d, stderr %q", status, errOut)
	}
}

func TestSettingAFlavorWritesItsFolderAndSaysWhatIsWrongWithIt(t *testing.T) {
	standin.Only(t)
	chosen := flavorFolder(t, "acme", map[string]string{"lenses/supply-chain.md": "A lens.\n"})
	deps := settingsMachine(t, "", nil)
	deps.Version, deps.PluginVersion = shipped.PluginVersion(), shipped.PluginVersion()
	out, errOut, status := gadfly(t, deps, "settings", "set", "flavor", chosen)
	if status != 0 || errOut != "" || out != "flavor = "+chosen+"\n" {
		t.Errorf("status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The folder that a review reads is there, before any review ran.
	written, _ := filepath.Glob(filepath.Join(deps.Home, ".local", "state", "gadfly", "resolved", "*", "core", "lenses", "supply-chain.md"))
	if len(written) != 1 {
		t.Errorf("the resolved folders hold %q, want the flavor's lens in one", written)
	}
	// A flavor with a fault is set all the same, and the fault is said at once.
	broken := flavorFolder(t, "broken", map[string]string{"overrides/core/lenses/security.md": "Ours.\n"})
	out, errOut, status = gadfly(t, deps, "settings", "set", "flavor", broken)
	if status != 0 || out != "flavor = "+broken+"\n" || !strings.HasPrefix(errOut, "warning: the flavor's resolved folder was not written ahead of time: ") || !strings.Contains(errOut, "records no `replaces`") {
		t.Errorf("a flavor with a fault: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The settings read a flavor's chain and its defaults, and no override, so they still read with that one.
	if _, errOut, status := gadfly(t, deps, "settings"); status != 0 {
		t.Errorf("gadfly settings with a flavor whose override has a fault: status %d, stderr %q", status, errOut)
	}
	// With a flavor whose chain cannot be read, a command that reads a setting stops on the fault: nobody
	// can say what the flavor would have set. The setting flavor itself can still be read and changed, which
	// is how the choice is mended.
	other := flavorFolder(t, "other", map[string]string{"gadfly-flavor.md": "---\nname: other\nsupports: 0\n---\n"})
	if _, errOut, status := gadfly(t, deps, "settings", "set", "flavor", other); status != 0 || !strings.Contains(errOut, "supports gadfly 0") {
		t.Errorf("a flavor of another major version: status %d, stderr %q", status, errOut)
	}
	if _, errOut, status := gadfly(t, deps, "settings"); status != 3 || !strings.Contains(errOut, filepath.Join(other, "gadfly-flavor.md")+": supports gadfly 0") {
		t.Errorf("gadfly settings with a flavor that cannot be read: status %d, stderr %q", status, errOut)
	}
	if out, _, status := gadfly(t, deps, "settings", "unset", "flavor"); status != 0 || out != "removed flavor\n" {
		t.Errorf("unset flavor: status %d, stdout %q", status, out)
	}
	if _, _, status := gadfly(t, deps, "settings"); status != 0 {
		t.Errorf("gadfly settings after the flavor was removed: status %d", status)
	}
}

func TestAnUpdateDoesNotStopOnAFlavorThatCannotBeRead(t *testing.T) {
	// A new major release meets a flavor that supports the old one. The steps that follow the binary still
	// run, without the flavor's defaults, and the last one says that the flavor could not be resolved.
	deps, d, _ := updateMachine(t, "3.5.0", "3.5.0")
	deps.PluginVersion = "3.5.0"
	chosen := flavorFolder(t, "acme", map[string]string{"gadfly-flavor.md": "---\nname: acme\nsupports: 2\n---\n", "defaults.json": `{"update": {"harnesses": ["pi"]}}`})
	home := deps.Home
	deps.LookupEnv = func(name string) (string, bool) {
		switch name {
		case "GADFLY_FLAVOR":
			return chosen, true
		case "XDG_CONFIG_HOME":
			return filepath.Join(home, "config"), true
		}
		return "", false
	}
	out, errOut, status := gadfly(t, deps, "update", "--finish")
	if status != 0 || !strings.Contains(errOut, "warning: the flavor's resolved folder was not written ahead of time: ") || !strings.Contains(errOut, "supports gadfly 2, and this is gadfly 3") {
		t.Errorf("status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The flavor's default for update.harnesses names pi, which is not on PATH. It was not read.
	if strings.Contains(out, "pi:") || strings.Contains(errOut, "pi:") {
		t.Errorf("the flavor's defaults were read:\n%s%s", out, errOut)
	}
	// The bot's step does not run without the flavor. A flavor can give the bot's name and the precheck's
	// time limit, and with gadfly's own defaults in their place the step would rewrite what the flavor set.
	botOrca(d, botAutomation("an older sentence", "an older precheck"))
	out, errOut, status = gadfly(t, deps, "update", "--finish")
	if status != 0 || !strings.Contains(errOut, "warning: the bot's automations were not looked at, because the flavor cannot be read: ") || len(d.Calls("orca")) != 0 {
		t.Errorf("the bot's step: status %d, stdout %q, stderr %q, and orca was asked %q", status, out, errOut, d.Calls("orca"))
	}
}

func TestFlavorCheckWritesTheFileAsOneWordOfTheKeepCommand(t *testing.T) {
	// A flavor under a folder such as Application Support has a space in its path, and the command that
	// the check prints has to hold the file as one word, or it cannot be pasted.
	standin.Only(t)
	dir := flavorFolder(t, "Application Support", map[string]string{
		"gadfly-flavor.md":                  "---\nname: acme\nsupports: " + majorOfPlugin() + "\n---\n",
		"overrides/core/lenses/security.md": override(t, "core/lenses/security.md", "0000", "Ours.\n"),
	})
	file := filepath.Join(dir, "overrides", "core", "lenses", "security.md")
	out, _, status := gadfly(t, flavorDeps(t, dir), "flavor", "check")
	if want := "  compare " + file + " with it. Then run `gadfly flavor keep '" + file + "'` in the flavor's source.\n"; status != 1 || !strings.HasSuffix(out, want) {
		t.Errorf("status %d\n%s\nwant it to end with\n%s", status, out, want)
	}
}

func TestAFlavorWithAWordOfALaterGadflyStopsNoReview(t *testing.T) {
	// The flavor was written for a release that has one more lens harness and one more word for a setting.
	// A machine on this release still reviews with it: the words that it does not know are passed over.
	standin.Only(t)
	dir := flavorFolder(t, "acme", map[string]string{
		"lenses/ledger.md": "A lens.\n",
		"defaults.json":    `{"lensModels": {"claude": {"default": "the-flavors-model"}, "a-later-harness": {"default": "m"}}, "update": {"attestation": "a-later-word"}}`,
	})
	deps := flavorDeps(t, dir)
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t), "--harness", "claude")
	if status != 0 || errOut != "" || !strings.Contains(out, "\nmodel.default: the-flavors-model\n") {
		t.Fatalf("the review: status %d, stderr %q\n%s", status, errOut, out)
	}
	// The machine's own model goes before the flavor's.
	if _, errOut, status := gadfly(t, deps, "settings", "set", "lensModels.claude.default", "my-own-model"); status != 0 {
		t.Fatalf("settings set: status %d, stderr %q", status, errOut)
	}
	if out, _, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t), "--harness", "claude"); status != 0 || !strings.Contains(out, "\nmodel.default: my-own-model\n") {
		t.Errorf("with the machine's own model: status %d\n%s", status, out)
	}
	// The setting whose word is not known has its strictest value, so that the flavor never gets a weaker
	// one than it meant, and every setting can be listed.
	if out, errOut, status := gadfly(t, deps, "settings"); status != 0 || errOut != "" || !regexp.MustCompile(`update\.attestation +required +flavor acme`).MatchString(out) {
		t.Errorf("gadfly settings: status %d, stderr %q\n%s", status, errOut, out)
	}
	// A word that this gadfly does not know can be a typing mistake as well. The check of the flavor says
	// each one with its file, and does not pass, so that the flavor's maintainer reads it.
	file := filepath.Join(dir, "defaults.json")
	out, errOut, status = gadfly(t, deps, "flavor", "check")
	want := "flavor: acme on default\n" +
		"unknown  " + file + " gives lensModels the harness a-later-harness, which this gadfly does not know\n" +
		"unknown  " + file + " gives update.attestation \"a-later-word\", which this gadfly does not know\n" +
		"  such a word is left out of the setting's value, and for update.attestation it counts as required and for risk.verdict as on.\n" +
		"  mend the word, or leave it for the gadfly that knows it.\n" +
		"it has no override\n"
	if status != 1 || errOut != "" || out != want {
		t.Errorf("flavor check: status %d, stderr %q\n%s\nwant\n%s", status, errOut, out, want)
	}
	// A model with no text is no model on any machine, and is the flavor's fault.
	bad := flavorFolder(t, "acme", map[string]string{"defaults.json": `{"lensModels": {"pi": {"default": ""}}}`})
	if _, errOut, status := gadfly(t, flavorDeps(t, bad), "method", "resolve", "--root", repoRoot(t), "--harness", "claude"); status != 3 ||
		!strings.Contains(errOut, filepath.Join(bad, "defaults.json")+": gives lensModels a value that is not valid: the model for pi.default is empty") {
		t.Errorf("a model with no text: status %d, stderr %q", status, errOut)
	}
}
