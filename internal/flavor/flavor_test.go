package flavor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// A plugin's folder, flavors beside it, and a home folder, all temporary. No test reads the plugin of this
// repository as a review's source, and none reads the home folder of the person who runs it.

// world is the files of one test.
type world struct {
	t *testing.T
	// home is the home folder, root the plugin's folder, and vars the variables of the process.
	home, root string
	vars       map[string]string
}

// The default flavor's files in every test: two lenses, a checklist, a recon step and a flow step.
var defaultFiles = map[string]string{
	"core/lenses/security.md":     "---\nname: security\nrequired: true\n---\n\nThe default security lens.\n",
	"core/lenses/correctness.md":  "---\nname: correctness\nrequired: true\n---\n\nThe default correctness lens.\n",
	"core/checklists/go.md":       "---\napplies-to: \"*.go\"\n---\n\nThe default Go checklist.\n",
	"core/recon/stacked-pr.md":    "---\nskills: [gadfly-review-pr]\n---\n\nA recon step.\n",
	"core/references/routing.md":  "The default routing step.\n",
	"core/references/_private.md": "A file that is left out.\n",
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, home: filepath.Join(dir, "home"), root: filepath.Join(dir, "plugin"), vars: map[string]string{}}
	w.write(filepath.Join(w.root, "package.json"), `{"name": "gadfly", "version": "4.1.0"}`)
	for path, text := range defaultFiles {
		w.write(filepath.Join(w.root, filepath.FromSlash(path)), text)
	}
	if err := os.MkdirAll(w.home, 0o755); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) write(path, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// flavor makes a flavor's folder with a top file, and returns the folder. parent is the value of its
// `parent`, or no text.
func (w *world) flavor(name, parent string) string {
	w.t.Helper()
	dir := filepath.Join(filepath.Dir(w.root), "flavors", name)
	top := "---\nname: " + name + "\nsupports: 4\n"
	if parent != "" {
		top += "parent: " + parent + "\n"
	}
	w.write(filepath.Join(dir, TopFile), top+"---\n\nThe flavor "+name+".\n")
	return dir
}

// override writes an override of a default file into a flavor, with a record of the hash that it replaces.
func (w *world) override(dir, target, replacesSum, text string) {
	w.t.Helper()
	w.write(filepath.Join(dir, overridesDir, filepath.FromSlash(target)),
		"---\nname: overriding\nreplaces: "+target+"\nreplaces-sha256: "+replacesSum+"\nreplaces-version: 4.0.0\n---\n\n"+text)
}

func (w *world) env() settings.Env {
	return settings.Env{Home: w.home, Lookup: func(name string) (string, bool) {
		v, ok := w.vars[name]
		return v, ok
	}}
}

// core is the binary's own copy of the default flavor: the same files as the plugin's.
func core() fstest.MapFS {
	fsys := fstest.MapFS{}
	for path, text := range defaultFiles {
		if !skipped(filepath.Base(path)) {
			fsys[path] = &fstest.MapFile{Data: []byte(text)}
		}
	}
	return fsys
}

var testNow = time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)

// resolve runs a resolve as a review does, with the plugin's folder.
func (w *world) resolve() (*Result, error) {
	return Resolve(Request{Settings: w.env(), Version: "4.1.0", PluginVersion: "4.1.0", Root: w.root, Core: core(), Now: testNow})
}

func (w *world) mustResolve() *Result {
	w.t.Helper()
	res, err := w.resolve()
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

func faultOf(t *testing.T, err error) *Fault {
	t.Helper()
	var f *Fault
	if !errors.As(err, &f) {
		t.Fatalf("err = %v, want a fault", err)
	}
	return f
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheDefaultFlavorAloneWritesNothing(t *testing.T) {
	w := newWorld(t)
	res := w.mustResolve()
	if res.Chain.String() != "default" || res.Tree != nil || res.Dir != "" || res.CoreDir != filepath.Join(w.root, "core") {
		t.Errorf("the result = %+v", res)
	}
	if want := []string{"flavor: default", "gadfly: 4.1.0"}; !reflect.DeepEqual(res.Coverage, want) {
		t.Errorf("coverage = %q, want %q", res.Coverage, want)
	}
	if _, err := os.Stat(filepath.Join(w.home, ".local")); err == nil {
		t.Error("the resolve wrote under the home folder")
	}
	// A variable that is set and empty turns a flavor off, whatever the settings file says.
	dir := w.flavor("acme", "")
	w.write(settings.FilePath(w.env()), `{"flavor": "`+dir+`"}`)
	if res := w.mustResolve(); res.Chain.String() != "acme on default" {
		t.Fatalf("with the file's flavor: %s", res.Chain)
	}
	w.vars["GADFLY_FLAVOR"] = ""
	if res := w.mustResolve(); res.Chain.String() != "default" || res.Dir != "" {
		t.Errorf("with the variable empty: %s, %q", res.Chain, res.Dir)
	}
	// The plugin's version is named when it is not the binary's.
	w.write(filepath.Join(w.root, "package.json"), `{"version": "4.0.2"}`)
	if res := w.mustResolve(); !reflect.DeepEqual(res.Coverage, []string{"flavor: default", "gadfly: 4.1.0", "warning: the plugin is at 4.0.2 and gadfly is at 4.1.0"}) {
		t.Errorf("coverage = %q", res.Coverage)
	}
}

func TestAFlavorAddsFilesAndReplacesOneWithAnOverride(t *testing.T) {
	w := newWorld(t)
	dir := w.flavor("acme", "")
	w.vars["GADFLY_FLAVOR"] = dir
	w.write(filepath.Join(dir, "lenses", "design-system.md"), "---\nname: design-system\n---\n\nAcme's own lens.\n")
	w.write(filepath.Join(dir, "grounding", "tokens.md"), "---\nskills: [gadfly-review-pr]\n---\n\nRead the tokens.\n")
	w.write(filepath.Join(dir, "after-review", "retro.md"), "A retrospective.\n")
	w.override(dir, "core/lenses/security.md", sum([]byte(defaultFiles["core/lenses/security.md"])), "Acme's security lens.\n")

	res := w.mustResolve()
	if res.Chain.String() != "acme on default" || res.Dir != filepath.Join(w.home, ".local", "state", "gadfly", "resolved", res.Tree.ID) || res.CoreDir != filepath.Join(res.Dir, "core") {
		t.Fatalf("the result = %+v", res)
	}
	// The added files are in their slot folders, the override is in the place of the file that it replaces,
	// and every other file is the default's.
	for path, want := range map[string]string{
		"core/lenses/design-system.md": "Acme's own lens.",
		"core/grounding/tokens.md":     "Read the tokens.",
		"core/after-review/retro.md":   "A retrospective.",
		"core/lenses/security.md":      "Acme's security lens.",
		"core/lenses/correctness.md":   "The default correctness lens.",
		"core/references/routing.md":   "The default routing step.",
	} {
		if got := read(t, filepath.Join(res.Dir, filepath.FromSlash(path))); !strings.Contains(got, want) {
			t.Errorf("%s holds\n%s\nwant %q in it", path, got, want)
		}
	}
	if strings.Contains(read(t, filepath.Join(res.CoreDir, "lenses", "security.md")), "The default security lens") {
		t.Error("the file that was replaced is still in the folder")
	}
	if _, err := os.Stat(filepath.Join(res.CoreDir, "references", "_private.md")); err == nil {
		t.Error("a file whose name starts with an underscore is in the folder")
	}
	// The manifest says where each file came from, and lists the files of each slot.
	m, err := ReadManifest(res.Dir)
	if err != nil {
		t.Fatal(err)
	}
	from := map[string]string{}
	slot := map[string]string{}
	for _, f := range m.Files {
		from[f.Path], slot[f.Path] = f.From, f.Slot
	}
	if m.Version != 1 || m.ID != res.Tree.ID || !reflect.DeepEqual(m.Chain, []ManifestFlavor{{Name: "acme", Folder: dir}}) ||
		from["core/lenses/security.md"] != "acme" || from["core/lenses/correctness.md"] != "default" || from["core/lenses/design-system.md"] != "acme" ||
		slot["core/grounding/tokens.md"] != "grounding" || slot["core/references/routing.md"] != "references" || len(m.Files) != 8 {
		t.Errorf("the manifest = %+v", m)
	}
	wantOverride := []ManifestOverride{{Path: "core/lenses/security.md", Flavor: "acme", ReplacesSHA256: sum([]byte(defaultFiles["core/lenses/security.md"])), ReplacesVersion: "4.0.0"}}
	if !reflect.DeepEqual(m.Overrides, wantOverride) {
		t.Errorf("the overrides = %+v, want %+v", m.Overrides, wantOverride)
	}
	if want := []string{"flavor: acme on default", "override: core/lenses/security.md by acme (current)", "gadfly: 4.1.0"}; !reflect.DeepEqual(res.Coverage, want) {
		t.Errorf("coverage = %q, want %q", res.Coverage, want)
	}

	// A second resolve of the same files is the same folder, and writes nothing into it: an empty folder
	// that the test put beside the tree's own is still there.
	marker := filepath.Join(res.Dir, "marker")
	mark := func() {
		t.Helper()
		if err := os.MkdirAll(marker, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mark()
	again := w.mustResolve()
	if _, err := os.Stat(marker); again.Dir != res.Dir || err != nil {
		t.Errorf("the second resolve gave %s, and the folder was written again: %v", again.Dir, err)
	}
	// The tree's files are read-only, so that nothing changes one by accident.
	lens := filepath.Join(res.Dir, "core", "lenses", "security.md")
	if info, err := os.Stat(lens); err != nil || info.Mode().Perm() != 0o444 {
		t.Errorf("the mode of a file of the tree = %v, %v, want 0444", info.Mode().Perm(), err)
	}
	// A file of the tree that somebody changed all the same makes the folder another tree than its name
	// stands for. The next resolve finds that, and writes the folder again.
	if err := os.Chmod(lens, 0o644); err != nil {
		t.Fatal(err)
	}
	w.write(lens, "changed behind gadfly's back\n")
	again = w.mustResolve()
	if again.Dir != res.Dir || !strings.HasSuffix(read(t, lens), "Acme's security lens.\n") {
		t.Errorf("after a file was changed: the resolve gave %s, and the file holds %q", again.Dir, read(t, lens))
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the folder with the changed file was kept, and not written again")
	}
	// So does a file that the tree lacks. The routing script reads a slot's folder by listing it, so a lens
	// that somebody put there would be routed, though the manifest does not name it.
	planted := filepath.Join(res.Dir, "core", "lenses", "planted.md")
	mark()
	w.write(planted, "---\nname: planted\nrequired: true\n---\n")
	again = w.mustResolve()
	if _, err := os.Stat(planted); again.Dir != res.Dir || err == nil {
		t.Errorf("after a file was added: the resolve gave %s, and the file is still there (%v)", again.Dir, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the folder with the added file was kept, and not written again")
	}
	// So does a link in the place of a file, though it leads to the same bytes.
	mark()
	aside := filepath.Join(w.home, "security.md")
	w.write(aside, read(t, lens))
	if err := os.Remove(lens); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(aside, lens); err != nil {
		t.Fatal(err)
	}
	again = w.mustResolve()
	if info, err := os.Lstat(lens); again.Dir != res.Dir || err != nil || !info.Mode().IsRegular() {
		t.Errorf("after a file became a link: the resolve gave %s, and the file is %v (%v)", again.Dir, info.Mode(), err)
	}
	// So does a manifest that somebody changed: a skill reads the files of a slot from it.
	mark()
	manifest := filepath.Join(res.Dir, manifestName)
	if err := os.Chmod(manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	w.write(manifest, strings.Replace(read(t, manifest), `"from": "default"`, `"from": "acme"`, 1))
	w.mustResolve()
	if _, err := os.Stat(marker); err == nil {
		t.Error("the folder with the changed manifest was kept, and not written again")
	}
	// So does a folder whose manifest is gone, such as one whose removal stopped half way.
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if again, err := w.resolve(); err != nil || again.Dir != res.Dir {
		t.Errorf("after the manifest was removed: %v", err)
	}
	if _, err := ReadManifest(res.Dir); err != nil {
		t.Errorf("the folder has no manifest again: %v", err)
	}
	// Nothing is left of the folders that were set aside.
	if listed, err := os.ReadDir(ResolvedDir(w.home)); err != nil || len(listed) != 1 {
		t.Errorf("the resolved folders: %v, %v, want the one", listed, err)
	}

	// The default file changes under the override: the override is behind, which is said and is no fault,
	// and the tree is another one.
	w.write(filepath.Join(w.root, "core", "lenses", "security.md"), "---\nname: security\n---\n\nThe default security lens, as a later release has it.\n")
	behind := w.mustResolve()
	if behind.Tree.ID == res.Tree.ID || !behind.Tree.Records[0].Behind {
		t.Errorf("after the default file changed: id %s (was %s), record %+v", behind.Tree.ID, res.Tree.ID, behind.Tree.Records[0])
	}
	if want := "override: core/lenses/security.md by acme (behind since 4.0.0)"; behind.Coverage[1] != want {
		t.Errorf("coverage = %q, want %q in it", behind.Coverage, want)
	}
	if m, err := ReadManifest(behind.Dir); err != nil || !m.Overrides[0].Behind {
		t.Errorf("the manifest of the tree that is behind = %+v, %v", m.Overrides, err)
	}
	if got := read(t, filepath.Join(behind.CoreDir, "lenses", "security.md")); !strings.Contains(got, "Acme's security lens.") {
		t.Errorf("the override is no longer in place:\n%s", got)
	}
}

func TestAChildFlavorOverridesItsParentsOverride(t *testing.T) {
	w := newWorld(t)
	parent := w.flavor("company", "")
	w.override(parent, "core/lenses/security.md", sum([]byte(defaultFiles["core/lenses/security.md"])), "The company's security lens.\n")
	w.write(filepath.Join(parent, "lenses", "privacy.md"), "The company's privacy lens.\n")
	w.write(filepath.Join(parent, defaultsName), `{"batch": {"max": 5}, "orgs": ["company"]}`)
	// The child names its parent by a path from its own folder, in the older name of the top file.
	child := filepath.Join(filepath.Dir(parent), "team")
	w.write(filepath.Join(child, LegacyTopFile), "---\nname: team\nsupports: 4\nparent: ../company\n---\n")
	companyOverride := read(t, filepath.Join(parent, overridesDir, "core", "lenses", "security.md"))
	// It replaces the company's override, so its record holds that file's hash, and it replaces a file that
	// the company added.
	w.write(filepath.Join(child, overridesDir, "core", "lenses", "security.md"),
		"---\nreplaces: core/lenses/security.md\nreplaces-sha256: "+sum([]byte(companyOverride))+"\n---\n\nThe team's security lens.\n")
	w.write(filepath.Join(child, overridesDir, "core", "lenses", "privacy.md"),
		"---\nreplaces: core/lenses/privacy.md\nreplaces-sha256: "+sum([]byte("The company's privacy lens.\n"))+"\n---\n\nThe team's privacy lens.\n")
	w.write(filepath.Join(child, defaultsName), `{"batch": {"max": 2}}`)
	w.vars["GADFLY_FLAVOR"] = child

	res := w.mustResolve()
	if res.Chain.String() != "team on company on default" {
		t.Fatalf("the chain = %s", res.Chain)
	}
	for path, want := range map[string]string{"core/lenses/security.md": "The team's security lens.", "core/lenses/privacy.md": "The team's privacy lens."} {
		if got := read(t, filepath.Join(res.Dir, filepath.FromSlash(path))); !strings.Contains(got, want) {
			t.Errorf("%s holds\n%s", path, got)
		}
	}
	wantCoverage := []string{
		"flavor: team on company on default",
		"override: core/lenses/security.md by company (current)",
		"override: core/lenses/privacy.md by team (current)",
		"override: core/lenses/security.md by team (current)",
		"gadfly: 4.1.0",
	}
	if !reflect.DeepEqual(res.Coverage, wantCoverage) {
		t.Errorf("coverage = %q, want %q", res.Coverage, wantCoverage)
	}
	// The parent's override changes: the child's is behind, by the hash alone.
	w.override(parent, "core/lenses/security.md", sum([]byte(defaultFiles["core/lenses/security.md"])), "The company's security lens, changed.\n")
	if res := w.mustResolve(); res.Coverage[3] != "override: core/lenses/security.md by team (behind)" {
		t.Errorf("coverage = %q", res.Coverage)
	}

	// The defaults: the first flavor that gives a key decides, from the chosen one toward the default.
	lookup, err := Defaults(res.Chain)
	if err != nil {
		t.Fatal(err)
	}
	if raw, name, ok := lookup("batch.max"); !ok || name != "team" || raw.(interface{ String() string }).String() != "2" {
		t.Errorf("batch.max = %v from %q (%v), want 2 from team", raw, name, ok)
	}
	if _, name, ok := lookup("orgs"); !ok || name != "company" {
		t.Errorf("orgs comes from %q (%v), want company", name, ok)
	}
	if _, _, ok := lookup("bot.name"); ok {
		t.Error("a key that no flavor gives has a default")
	}
}

func TestAFlavorThatCannotBeUsedIsAFaultThatNamesItsFile(t *testing.T) {
	sec := sum([]byte(defaultFiles["core/lenses/security.md"]))
	for name, c := range map[string]struct {
		// make builds the flavor, and returns the value of the setting and the file that the fault names.
		make func(w *world) (chosen, file string)
		want string
	}{
		"a folder with no top file": {func(w *world) (string, string) {
			dir := filepath.Join(w.home, "empty")
			w.write(filepath.Join(dir, "lenses", "x.md"), "x\n")
			return dir, dir
		}, "the folder holds no gadfly-flavor.md"},
		"a top file with no name": {func(w *world) (string, string) {
			dir := filepath.Join(w.home, "nameless")
			w.write(filepath.Join(dir, TopFile), "---\nsupports: 4\n---\n")
			return dir, filepath.Join(dir, TopFile)
		}, "gives the flavor no name"},
		"another major version": {func(w *world) (string, string) {
			dir := filepath.Join(w.home, "old")
			w.write(filepath.Join(dir, TopFile), "---\nname: old\nsupports: 3\n---\n")
			return dir, filepath.Join(dir, TopFile)
		}, "supports gadfly 3, and this is gadfly 4"},
		"a parent that is not there": {func(w *world) (string, string) {
			dir := w.flavor("orphan", "../gone")
			return dir, filepath.Join(filepath.Dir(dir), "gone")
		}, "the flavor's folder does not exist"},
		"a chain that comes back": {func(w *world) (string, string) {
			a := w.flavor("a", "../b")
			w.flavor("b", "../a")
			return a, filepath.Join(filepath.Dir(a), "b", TopFile)
		}, "the chain of parents comes back to"},
		"a flavor from an extension": {func(w *world) (string, string) {
			return w.flavor("ext", "extension:acme"), filepath.Join(filepath.Dir(w.root), "flavors", "ext", TopFile)
		}, "no extension of that name is registered"},
		"an added file with the name of a default file": {func(w *world) (string, string) {
			dir := w.flavor("clash", "")
			w.write(filepath.Join(dir, "lenses", "security.md"), "Another security lens.\n")
			return dir, filepath.Join(dir, "lenses", "security.md")
		}, "has the name of a file of the default flavor, core/lenses/security.md, and records no override"},
		"an override with no record": {func(w *world) (string, string) {
			dir := w.flavor("bare", "")
			w.write(filepath.Join(dir, overridesDir, "core", "lenses", "security.md"), "---\nname: security\n---\n\nNo record.\n")
			return dir, filepath.Join(dir, overridesDir, "core", "lenses", "security.md")
		}, "records no `replaces`"},
		"an override with no hash": {func(w *world) (string, string) {
			dir := w.flavor("hashless", "")
			w.write(filepath.Join(dir, overridesDir, "core", "lenses", "security.md"), "---\nreplaces: core/lenses/security.md\n---\n")
			return dir, filepath.Join(dir, overridesDir, "core", "lenses", "security.md")
		}, "records no `replaces-sha256`"},
		"an override whose record names another file": {func(w *world) (string, string) {
			dir := w.flavor("moved", "")
			w.write(filepath.Join(dir, overridesDir, "core", "lenses", "security.md"), "---\nreplaces: core/lenses/correctness.md\nreplaces-sha256: "+sec+"\n---\n")
			return dir, filepath.Join(dir, overridesDir, "core", "lenses", "security.md")
		}, "records that it replaces core/lenses/correctness.md, and its place says core/lenses/security.md"},
		"an override of a file that nothing holds": {func(w *world) (string, string) {
			dir := w.flavor("missing", "")
			w.write(filepath.Join(dir, overridesDir, "core", "lenses", "nothing.md"), "---\nreplaces: core/lenses/nothing.md\nreplaces-sha256: "+sec+"\n---\n")
			return dir, filepath.Join(dir, overridesDir, "core", "lenses", "nothing.md")
		}, "which nothing below the flavor missing holds"},
		"an override outside the four folders": {func(w *world) (string, string) {
			dir := w.flavor("reach", "")
			w.write(filepath.Join(dir, overridesDir, "agents", "reviewer.md"), "---\nreplaces: agents/reviewer.md\nreplaces-sha256: "+sec+"\n---\n")
			return dir, filepath.Join(dir, overridesDir, "agents", "reviewer.md")
		}, "agents/reviewer.md is in none of them"},
		"an override of a script": {func(w *world) (string, string) {
			dir := w.flavor("script", "")
			w.write(filepath.Join(dir, overridesDir, "core", "scripts", "route.py"), "---\nreplaces: core/scripts/route.py\nreplaces-sha256: "+sec+"\n---\n")
			return dir, filepath.Join(dir, overridesDir, "core", "scripts", "route.py")
		}, "core/scripts/route.py is in none of them"},
	} {
		w := newWorld(t)
		chosen, file := c.make(w)
		w.vars["GADFLY_FLAVOR"] = chosen
		_, err := w.resolve()
		f := faultOf(t, err)
		if f.File != file || !strings.Contains(f.Msg, c.want) {
			t.Errorf("%s: the fault names %s and says %q\nwant %s and %q in it", name, f.File, f.Msg, file, c.want)
		}
		if _, err := os.Stat(ResolvedDir(w.home)); err == nil {
			t.Errorf("%s: a resolved folder was written", name)
		}
	}
}

func TestASettingThatNamesNoFolderIsTheSettingsOwnError(t *testing.T) {
	// The settings check the value before any flavor is read, and name the setting and where it came from.
	w := newWorld(t)
	w.vars["GADFLY_FLAVOR"] = filepath.Join(w.home, "nowhere")
	_, err := w.resolve()
	var invalid *settings.Invalid
	if !errors.As(err, &invalid) || invalid.Key != "flavor" {
		t.Errorf("err = %v, want the settings' error for the key flavor", err)
	}
}

func TestAFlavorsDefaultsCannotSetWhatIsTheMachinesOwn(t *testing.T) {
	for name, text := range map[string]string{
		"the release that the machine is held at": `{"update": {"version": "4.0.0"}}`,
		"the flavor itself":                       `{"flavor": "/somewhere"}`,
	} {
		w := newWorld(t)
		dir := w.flavor("acme", "")
		w.write(filepath.Join(dir, defaultsName), text)
		chain, err := Load(dir, "4", w.env())
		if err != nil {
			t.Fatal(err)
		}
		_, err = Defaults(chain)
		if f := faultOf(t, err); f.File != filepath.Join(dir, defaultsName) || !strings.Contains(f.Msg, "which a flavor cannot default") {
			t.Errorf("%s: the fault = %+v", name, f)
		}
	}
	// A file that is no JSON object is a fault too, and a key that this gadfly does not know is passed over.
	w := newWorld(t)
	dir := w.flavor("acme", "")
	w.write(filepath.Join(dir, defaultsName), `[1, 2]`)
	chain, _ := Load(dir, "4", w.env())
	if _, err := Defaults(chain); faultOf(t, err).File != filepath.Join(dir, defaultsName) {
		t.Errorf("a list: %v", err)
	}
	w.write(filepath.Join(dir, defaultsName), `{"someday": {"key": 1}, "orgs": ["acme"]}`)
	lookup, err := Defaults(chain)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := lookup("orgs"); !ok {
		t.Error("the known key of a file with an unknown one has no default")
	}
	// A value that is no value of its key is a fault of the file, with the key: a review stops on it, and
	// does not go on with a default that every command would refuse.
	for text, want := range map[string]string{
		`{"batch": {"max": "two"}}`:                      "gives batch.max a value that is not valid: must be a whole number",
		`{"batch": {"max": 0}}`:                          "gives batch.max a value that is not valid: must be at least 1",
		`{"flavors": {"keepDays": 0}, "orgs": ["a"]}`:    "gives flavors.keepDays a value that is not valid: must be at least 1",
		`{"bot": {"projectFolder": "orca/projects"}}`:    `"orca/projects" is no full path`,
		`{"bot": {"precheckPath": ["/usr/bin", "bin"]}}`: `"bin" is no full path`,
		// What depends on the machine or on the release is left to the read of the key: a folder that is not
		// there, and a word that only a newer gadfly has among a key's named values.
		`{"cloneRoots": ["/a/folder/that/is/not/there"]}`:               "",
		`{"bot": {"projectFolder": "/a/folder/that/is/not/there"}}`:     "",
		`{"bot": {"precheckPath": ["/usr/bin", "~/not/there/bin"]}}`:    "",
		`{"update": {"harnesses": ["claude", "a-later-harness"]}}`:      "",
		`{"update": {"attestation": "a-later-word"}}`:                   "",
		`{"extensions": {"syncOn": ["precheck", "a-later-time"]}}`:      "",
		`{"lensModels": {"a-later-harness": {"default": "<a model>"}}}`: "",
	} {
		w.write(filepath.Join(dir, defaultsName), text)
		_, err := Defaults(chain)
		if want == "" {
			if err != nil {
				t.Errorf("%s: %v", text, err)
			}
			continue
		}
		if f := faultOf(t, err); f.File != filepath.Join(dir, defaultsName) || !strings.Contains(f.Msg, want) {
			t.Errorf("%s: the fault = %+v, want %q", text, f, want)
		}
	}
	// Such a file stops a resolve, though the resolve reads no setting that the file gives.
	w.write(filepath.Join(dir, defaultsName), `{"batch": {"max": 0}}`)
	w.vars["GADFLY_FLAVOR"] = dir
	if _, err := w.resolve(); !strings.Contains(faultOf(t, err).Msg, "gives batch.max a value that is not valid") {
		t.Errorf("a resolve with such a file: %v", err)
	}
}

func TestTheChosenFlavorIsAFullPathAndAParentCanStartAtItsChild(t *testing.T) {
	w := newWorld(t)
	company := w.flavor("company", "")
	team := w.flavor("team", "../company")
	// A parent's path starts from the folder of the flavor that names it.
	chain, err := Load(team, "4", w.env())
	if err != nil || chain.String() != "team on company on default" || chain[1].Dir != company {
		t.Fatalf("chain = %v, %v", chain, err)
	}
	// The chosen flavor has no flavor that names it. A path that is not full would start in the working
	// folder, which at a review is the repository under review: a pull request could then supply the
	// review's own lenses. So it is a fault, also where such a folder is there.
	t.Chdir(filepath.Dir(team))
	for _, value := range []string{"team", "./team", "../" + filepath.Base(filepath.Dir(team)) + "/team"} {
		_, err := Load(value, "4", w.env())
		if f := faultOf(t, err); !strings.Contains(f.Msg, "names the flavor "+value+", which is no full path") {
			t.Errorf("%s: the fault = %+v", value, f)
		}
	}
	// A path under the home folder is a full one.
	w.write(filepath.Join(w.home, "flavors", "mine", TopFile), "---\nname: mine\nsupports: 4\n---\n")
	if chain, err := Load("~/flavors/mine", "4", w.env()); err != nil || chain.String() != "mine on default" {
		t.Errorf("a path under ~: %v, %v", chain, err)
	}
}

func TestAChildFlavorReplacesItsParentsGroundingStep(t *testing.T) {
	w := newWorld(t)
	company := w.flavor("company", "")
	w.write(filepath.Join(company, "grounding", "tickets.md"), "---\nskills: [gadfly-review-pr]\n---\n\nThe company's ticket step.\n")
	team := w.flavor("team", company)
	w.vars["GADFLY_FLAVOR"] = team
	// A file of the same name in the child's own slot folder is a fault, and the fault says where an
	// override of it goes.
	w.write(filepath.Join(team, "grounding", "tickets.md"), "The team's ticket step.\n")
	_, err := w.resolve()
	place := filepath.Join(overridesDir, "core", "grounding", "tickets.md")
	if f := faultOf(t, err); !strings.Contains(f.Msg, place) {
		t.Fatalf("the fault = %+v, want it to name %s", f, place)
	}
	// At that place, with a record of the parent's file, it replaces the parent's step.
	if err := os.Remove(filepath.Join(team, "grounding", "tickets.md")); err != nil {
		t.Fatal(err)
	}
	parent := sum([]byte(read(t, filepath.Join(company, "grounding", "tickets.md"))))
	w.write(filepath.Join(team, place), "---\nskills: [gadfly-review-pr]\nreplaces: core/grounding/tickets.md\nreplaces-sha256: "+parent+"\n---\n\nThe team's ticket step.\n")
	res := w.mustResolve()
	if text := read(t, filepath.Join(res.CoreDir, "grounding", "tickets.md")); !strings.HasSuffix(text, "The team's ticket step.\n") {
		t.Errorf("the grounding step in effect = %q", text)
	}
	if got := res.Tree.Records; len(got) != 1 || got[0].Below != "company" || got[0].Behind {
		t.Errorf("the records = %+v", got)
	}
	// An override of a file in neither the four folders nor those two is still a fault.
	w.write(filepath.Join(team, overridesDir, "core", "scripts", "route.py"), "---\nreplaces: core/scripts/route.py\nreplaces-sha256: 00\n---\n")
	if _, err := w.resolve(); !strings.Contains(faultOf(t, err).Msg, "is in none of them") {
		t.Errorf("an override of a script: %v", err)
	}
}

func TestTwoChainsWithTheSameFilesAreTwoFolders(t *testing.T) {
	// Two flavors that only give defaults add no file, so the files of their trees are the same. The
	// manifest names the chain, and a skill reads it, so each has a folder of its own.
	w := newWorld(t)
	one, other := w.flavor("one", ""), w.flavor("other", "")
	w.vars["GADFLY_FLAVOR"] = one
	first := w.mustResolve()
	w.vars["GADFLY_FLAVOR"] = other
	second := w.mustResolve()
	if first.Tree.ID == second.Tree.ID {
		t.Fatalf("both chains give the folder %s", first.Tree.ID)
	}
	for res, want := range map[*Result]string{first: "one", second: "other"} {
		m, err := ReadManifest(res.Dir)
		if err != nil || len(m.Chain) != 1 || m.Chain[0].Name != want {
			t.Errorf("the manifest of %s names %+v, %v", want, m.Chain, err)
		}
	}
}

func TestAFlavorThroughALinkIsTheFolderOfItsOwnPath(t *testing.T) {
	// A terminal and a review can spell one flavor in two ways. Both give one resolved folder, or the
	// command that writes the folder ahead of a review would write another than the review asks for.
	w := newWorld(t)
	dir := w.flavor("acme", "")
	w.write(filepath.Join(dir, "lenses", "design-system.md"), "Acme's own lens.\n")
	link := filepath.Join(w.home, "the-flavor")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	w.vars["GADFLY_FLAVOR"] = dir
	direct := w.mustResolve()
	w.vars["GADFLY_FLAVOR"] = link
	linked := w.mustResolve()
	if direct.Dir != linked.Dir {
		t.Errorf("the flavor by its path gives %s, and through a link %s", direct.Dir, linked.Dir)
	}
	// The manifest names the folder itself both times, so the second resolve wrote nothing.
	if m, err := ReadManifest(linked.Dir); err != nil || m.Chain[0].Folder != dir {
		t.Errorf("the manifest names %+v, %v, want the folder %s", m.Chain, err, dir)
	}
	// A fault still names the path that the setting gave.
	w.write(filepath.Join(dir, TopFile), "---\nname: acme\nsupports: 3\n---\n")
	if _, err := w.resolve(); faultOf(t, err).File != filepath.Join(link, TopFile) {
		t.Errorf("the fault names %s, want the file under %s", faultOf(t, err).File, link)
	}
}

func TestAResolvedFoldersNameIsTheHashOfItsManifest(t *testing.T) {
	// A folder is whole only with the manifest that this gadfly writes. So the name has to follow the
	// manifest, its form too: were the name the same under two forms, a sweep on an old binary and a review
	// on a new one would each set the other's folder aside, at every resolve.
	w := newWorld(t)
	dir := w.flavor("acme", "")
	w.write(filepath.Join(dir, "lenses", "design-system.md"), "Acme's own lens.\n")
	w.override(dir, "core/lenses/security.md", sum([]byte(defaultFiles["core/lenses/security.md"])), "Acme's security lens.\n")
	w.vars["GADFLY_FLAVOR"] = dir
	res := w.mustResolve()
	var m Manifest
	if err := json.Unmarshal([]byte(read(t, filepath.Join(res.Dir, manifestName))), &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != filepath.Base(res.Dir) || m.Version != 1 {
		t.Fatalf("the manifest names %q at version %d, and the folder is %s", m.ID, m.Version, res.Dir)
	}
	// The name is the hash of the manifest as it is with no name in it.
	m.ID = ""
	blank, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if want := sum(append(blank, '\n'))[:12]; filepath.Base(res.Dir) != want {
		t.Errorf("the folder is %s, and the hash of its manifest gives %s", filepath.Base(res.Dir), want)
	}
}

func TestAFaultIsTheInnermostFlavorsWhereOneFolderLiesInsideAnother(t *testing.T) {
	// An organization's flavor, and a team's flavor in a folder inside it. Each comes from an extension. A
	// fault in the team's file is the team's extension's to mend, though the organization's folder holds
	// the file too.
	chain := Chain{
		{Name: "pay", Dir: "/flavors/org/teams/pay", Extension: "team"},
		{Name: "org", Dir: "/flavors/org", Extension: "org"},
	}
	for file, want := range map[string]string{
		"/flavors/org/teams/pay/defaults.json": syncFix("team"),
		"/flavors/org/defaults.json":           syncFix("org"),
		"/flavors/org-archive/defaults.json":   "",
		"/elsewhere/defaults.json":             "",
	} {
		err := chain.supplied(fault(file, "is not one JSON object"))
		if got := faultOf(t, err).Fix; got != want {
			t.Errorf("%s: the fix = %q, want %q", file, got, want)
		}
	}
	// A plain flavor inside an extension's folder is the person's own, and gets no fix of a sync.
	mixed := Chain{{Name: "mine", Dir: "/flavors/org/mine"}, {Name: "org", Dir: "/flavors/org", Extension: "org"}}
	if got := faultOf(t, mixed.supplied(fault("/flavors/org/mine/defaults.json", "x"))).Fix; got != "" {
		t.Errorf("a plain flavor inside an extension's folder: the fix = %q", got)
	}
}

func TestAFileThatTheFrontmatterReaderCannotReadIsAFaultAndIsNotKept(t *testing.T) {
	for name, form := range map[string]func(string) string{
		"Windows line endings": func(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") },
		"a byte-order mark":    func(text string) string { return "\ufeff" + text },
		// The first line ends in a plain line break and the others do not, as after an edit on another
		// system. The closing line is then no closing line.
		"Windows line endings after the first line": func(text string) string {
			return "---\n" + strings.ReplaceAll(strings.TrimPrefix(text, "---\n"), "\n", "\r\n")
		},
		// One line of the frontmatter alone has the other ending.
		"one Windows line ending in the frontmatter": func(text string) string {
			first := strings.Index(text, "\n") + 1
			second := first + strings.Index(text[first:], "\n")
			return text[:second] + "\r" + text[second:]
		},
		// The closing line has it, and the text below holds a rule, which the reader would take for the
		// closing line.
		"a Windows closing line above a rule in the text": func(text string) string {
			return strings.Replace(text, "\n---\n", "\n---\r\n", 1) + "\nA rule:\n\n---\n\nand more.\n"
		},
		"carriage returns alone": func(text string) string { return strings.ReplaceAll(text, "\n", "\r") },
		"no closing line":        func(text string) string { return strings.Replace(text, "\n---\n", "\n", 1) },
	} {
		// A top file.
		w := newWorld(t)
		dir := w.flavor("acme", "")
		w.write(filepath.Join(dir, TopFile), form("---\nname: acme\nsupports: 4\n---\n"))
		_, err := Load(dir, "4", w.env())
		if f := faultOf(t, err); f.File != filepath.Join(dir, TopFile) || !strings.Contains(f.Msg, "the frontmatter cannot be read") {
			t.Errorf("%s, in a top file: the fault = %+v", name, f)
		}
		// An override. keep would take it for a file with no frontmatter, and put a second block in front
		// of the lens's own, so it refuses the file and leaves it as it is.
		w = newWorld(t)
		dir = w.flavor("acme", "")
		file := filepath.Join(dir, overridesDir, "core", "lenses", "security.md")
		text := form("---\nname: security\nrequired: true\n---\n\nAcme's lens.\n")
		w.write(file, text)
		_, err = Keep(file, "4.1.0", w.env(), core())
		if f := faultOf(t, err); !strings.Contains(f.Msg, "the frontmatter cannot be read") || read(t, file) != text {
			t.Errorf("%s, in an override: the fault = %+v, and the file is %q", name, f, read(t, file))
		}
		w.vars["GADFLY_FLAVOR"] = dir
		if _, err := w.resolve(); !strings.Contains(faultOf(t, err).Msg, "the frontmatter cannot be read") {
			t.Errorf("%s: a resolve with such an override: %v", name, err)
		}
	}
}

func TestKeepRewritesEveryLineOfAKeyThatComesTwice(t *testing.T) {
	// The reader takes the last line of a key. A record that is in a file twice, as after a merge, has to
	// change in both places, or keep would say kept and check would still say behind.
	w := newWorld(t)
	dir := w.flavor("acme", "")
	file := filepath.Join(dir, overridesDir, "core", "lenses", "security.md")
	w.write(file, "---\nname: security\nreplaces: core/lenses/security.md\nreplaces-sha256: aaaa\nreplaces-version: 3.0.0\nreplaces-sha256: bbbb\n---\n\nAcme's lens.\n")
	if _, err := Keep(file, "4.1.0", w.env(), core()); err != nil {
		t.Fatal(err)
	}
	now := sum([]byte(defaultFiles["core/lenses/security.md"]))
	if want := "---\nname: security\nreplaces: core/lenses/security.md\nreplaces-sha256: " + now + "\nreplaces-version: 4.1.0\nreplaces-sha256: " + now + "\n---\n\nAcme's lens.\n"; read(t, file) != want {
		t.Errorf("the file after keep:\n%s\nwant\n%s", read(t, file), want)
	}
	w.vars["GADFLY_FLAVOR"] = dir
	if res := w.mustResolve(); res.Tree.Records[0].Behind {
		t.Errorf("the override is still behind: %+v", res.Tree.Records[0])
	}
}

func TestAFolderThatCannotBeWrittenNamesThePluginThatItsNameCameFrom(t *testing.T) {
	// At a review the folder's name comes from the plugin's files, so the error carries the plugin's
	// folder for the command that writes the folder ahead of time.
	w := newWorld(t)
	w.vars["GADFLY_FLAVOR"] = w.flavor("acme", "")
	w.write(filepath.Join(w.home, ".local"), "in the way\n")
	_, err := w.resolve()
	var notWritten *NotWritten
	if !errors.As(err, &notWritten) || notWritten.Root != w.root {
		t.Errorf("err = %v, with the root %q, want %q", err, notWritten.Root, w.root)
	}
}

func TestTheBinarysCopyGivesTheFolderThatAReviewWorksOut(t *testing.T) {
	w := newWorld(t)
	dir := w.flavor("acme", "")
	w.vars["GADFLY_FLAVOR"] = dir
	w.write(filepath.Join(dir, "lenses", "design-system.md"), "Acme's own lens.\n")
	// Ahead of a review there is no plugin's folder: the files are the binary's own copy.
	ahead, err := Resolve(Request{Settings: w.env(), Version: "4.1.0", PluginVersion: "4.1.0", Core: core(), Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	review := w.mustResolve()
	if ahead.Dir == "" || ahead.Dir != review.Dir || ahead.Tree.ID != review.Tree.ID {
		t.Errorf("ahead of the review %s, at the review %s", ahead.Dir, review.Dir)
	}
	// A plugin whose files differ from the binary's copy gets a folder of its own.
	w.write(filepath.Join(w.root, "core", "lenses", "correctness.md"), "A correctness lens of another release.\n")
	if other := w.mustResolve(); other.Dir == ahead.Dir {
		t.Error("a plugin with another file got the folder of the binary's copy")
	}
}

func TestAFolderThatIsNotThereAndCannotBeWrittenSaysSo(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the superuser can write everywhere")
	}
	w := newWorld(t)
	dir := w.flavor("acme", "")
	w.vars["GADFLY_FLAVOR"] = dir
	w.write(filepath.Join(dir, "lenses", "design-system.md"), "Acme's own lens.\n")
	// Written ahead of time, and then the folder that holds it is closed to writes, as a sandbox closes it.
	first := w.mustResolve()
	base := ResolvedDir(w.home)
	if err := os.Chmod(base, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(base, 0o755) })
	if again, err := w.resolve(); err != nil || again.Dir != first.Dir {
		t.Errorf("a folder that is there: %v, %v", again, err)
	}
	// Another tree is not there, and cannot be written.
	w.write(filepath.Join(dir, "lenses", "second.md"), "A second lens.\n")
	_, err := w.resolve()
	var refused *NotWritten
	if !errors.As(err, &refused) || !strings.HasPrefix(refused.Dir, base) {
		t.Errorf("err = %v, want a folder that could not be written", err)
	}
}

func TestTwoResolvesAtOnceLeaveOneWholeFolderAndOldOnesAreRemoved(t *testing.T) {
	w := newWorld(t)
	dir := w.flavor("acme", "")
	w.vars["GADFLY_FLAVOR"] = dir
	w.write(filepath.Join(dir, "lenses", "design-system.md"), "Acme's own lens.\n")
	var wg sync.WaitGroup
	dirs := make([]string, 8)
	errs := make([]error, 8)
	for i := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := w.resolve()
			if err == nil {
				dirs[i] = res.Dir
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for i := range dirs {
		if errs[i] != nil || dirs[i] != dirs[0] {
			t.Fatalf("resolve %d gave %q, %v; the first gave %q", i, dirs[i], errs[i], dirs[0])
		}
	}
	listed, err := os.ReadDir(ResolvedDir(w.home))
	if err != nil || len(listed) != 1 {
		t.Fatalf("the resolved folders = %v, %v, want one", listed, err)
	}
	if m, err := ReadManifest(dirs[0]); err != nil || len(m.Files) != 6 {
		t.Errorf("the folder is not whole: %+v, %v", m, err)
	}

	// A folder that nobody used for the days of the setting is removed at the next resolve of another one.
	// One that was used later is kept.
	old, recent := dirs[0], ""
	w.write(filepath.Join(dir, "lenses", "second.md"), "A second lens.\n")
	eight := testNow.Add(8 * 24 * time.Hour)
	res, err := Resolve(Request{Settings: w.env(), Version: "4.1.0", PluginVersion: "4.1.0", Root: w.root, Core: core(), Now: eight})
	if err != nil {
		t.Fatal(err)
	}
	recent = res.Dir
	if _, err := os.Stat(old); err == nil {
		t.Error("the folder of eight days ago is still there")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("the folder that was just used is gone")
	}
}

func TestCheckNamesEachOverrideThatIsBehindAndShowsWhatChanged(t *testing.T) {
	w := newWorld(t)
	company := w.flavor("company", "")
	// The company's override was written against an older text of the default file.
	older := "---\nname: security\nrequired: true\n---\n\nThe default security lens, as 4.0.0 had it.\nA line that went.\n"
	w.override(company, "core/lenses/security.md", sum([]byte(older)), "The company's security lens.\n")
	w.override(company, "core/checklists/go.md", sum([]byte(defaultFiles["core/checklists/go.md"])), "The company's Go checklist.\n")
	team := w.flavor("team", "../company")
	w.write(filepath.Join(team, overridesDir, "core", "lenses", "security.md"), "---\nreplaces: core/lenses/security.md\nreplaces-sha256: 0000\n---\n\nThe team's.\n")

	var asked []string
	fetch := func(_ context.Context, version, path string) ([]byte, error) {
		asked = append(asked, version+" "+path)
		return []byte(older), nil
	}
	report, err := Check(context.Background(), team, "4.1.0", w.env(), core(), fetch)
	if err != nil {
		t.Fatal(err)
	}
	if report.Chain.String() != "team on company on default" || report.Behind != 2 || len(report.Verdicts) != 3 {
		t.Fatalf("the report = %+v", report)
	}
	// The override of a default file that is behind: the older file is fetched at the recorded version, and
	// the verdict shows how the default file changed since.
	behind := report.Verdicts[1]
	want := []string{"  ---", "  ", "- The default security lens, as 4.0.0 had it.", "- A line that went.", "+ The default security lens."}
	if behind.Path != "core/lenses/security.md" || behind.Flavor != "company" || !behind.Behind || !reflect.DeepEqual(behind.Changed, want) || behind.FetchErr != "" {
		t.Errorf("the company's override = %+v\nchanged %q\nwant    %q", behind.Record, behind.Changed, want)
	}
	if !reflect.DeepEqual(asked, []string{"4.0.0 core/lenses/security.md"}) {
		t.Errorf("fetched %q", asked)
	}
	// One that is current, and one of another flavor's file, which has no version to fetch.
	if current := report.Verdicts[0]; current.Path != "core/checklists/go.md" || current.Behind {
		t.Errorf("the current override = %+v", current.Record)
	}
	if child := report.Verdicts[2]; child.Flavor != "team" || !child.Behind || child.Changed != nil || !strings.Contains(child.FetchErr, "a file of the flavor company, which carries no version") {
		t.Errorf("the team's override = %+v, %q", child.Record, child.FetchErr)
	}
	// A fetch that fails is said, and the verdict still holds the file that is replaced now.
	report, err = Check(context.Background(), company, "4.1.0", w.env(), core(), func(context.Context, string, string) ([]byte, error) {
		return nil, errors.New("gh: not logged in")
	})
	if err != nil || report.Verdicts[1].FetchErr != "gh: not logged in" || string(report.Verdicts[1].Now) != defaultFiles["core/lenses/security.md"] {
		t.Errorf("a fetch that fails: %+v, %v", report, err)
	}
	// The default flavor alone has nothing to check.
	if report, err := Check(context.Background(), "", "4.1.0", w.env(), core(), fetch); err != nil || len(report.Verdicts) != 0 || report.Chain.String() != "default" {
		t.Errorf("the default flavor alone: %+v, %v", report, err)
	}
}

func TestKeepWritesTheRecordOfTheFileThatIsReplacedNow(t *testing.T) {
	w := newWorld(t)
	company := w.flavor("company", "")
	file := filepath.Join(company, overridesDir, "core", "lenses", "security.md")
	// A new override with no record yet, and with a line of its own in the frontmatter.
	w.write(file, "---\nname: security\nrequired: true\n---\n\nThe company's security lens.\n")
	rec, err := Keep(file, "4.1.0", w.env(), core())
	if err != nil {
		t.Fatal(err)
	}
	now := sum([]byte(defaultFiles["core/lenses/security.md"]))
	want := "---\nname: security\nrequired: true\nreplaces: core/lenses/security.md\nreplaces-sha256: " + now + "\nreplaces-version: 4.1.0\n---\n\nThe company's security lens.\n"
	if got := read(t, file); got != want || rec.Behind || rec.ReplacesSum != now || rec.ReplacesVersion != "4.1.0" {
		t.Errorf("the file is\n%s\nwant\n%s\nand the record %+v", got, want, rec)
	}
	// It is current now, for a review and for the check.
	if report, err := Check(context.Background(), company, "4.1.0", w.env(), core(), nil); err != nil || report.Behind != 0 {
		t.Errorf("after keep: %+v, %v", report, err)
	}
	// An override that is behind gets the new hash and version, and nothing else in the file changes.
	stale := strings.Replace(want, now, "1111", 1)
	stale = strings.Replace(stale, "replaces-version: 4.1.0", "replaces-version: 4.0.0", 1)
	w.write(file, stale)
	if _, err := Keep(file, "4.1.0", w.env(), core()); err != nil || read(t, file) != want {
		t.Errorf("a stale record: %v\n%s", err, read(t, file))
	}
	// An override of another flavor's file records that file's hash and no version.
	team := w.flavor("team", "../company")
	child := filepath.Join(team, overridesDir, "core", "lenses", "security.md")
	w.write(child, "The team's security lens, with no frontmatter.\n")
	if _, err := Keep(child, "4.1.0", w.env(), core()); err != nil {
		t.Fatal(err)
	}
	wantChild := "---\nreplaces: core/lenses/security.md\nreplaces-sha256: " + sum([]byte(want)) + "\nreplaces-version: \"\"\n---\nThe team's security lens, with no frontmatter.\n"
	if got := read(t, child); got != wantChild {
		t.Errorf("the child's file is\n%s\nwant\n%s", got, wantChild)
	}
	w.vars["GADFLY_FLAVOR"] = team
	if res := w.mustResolve(); res.Coverage[2] != "override: core/lenses/security.md by team (current)" {
		t.Errorf("coverage = %q", res.Coverage)
	}
	// A file that is no override is refused, and so is an override of a file that nothing holds.
	if _, err := Keep(filepath.Join(company, TopFile), "4.1.0", w.env(), core()); !strings.Contains(faultOf(t, err).Msg, "so it is no override") {
		t.Errorf("a file outside the overrides folder: %v", err)
	}
	w.write(filepath.Join(company, overridesDir, "core", "lenses", "nothing.md"), "x\n")
	if _, err := Keep(filepath.Join(company, overridesDir, "core", "lenses", "nothing.md"), "4.1.0", w.env(), core()); !strings.Contains(faultOf(t, err).Msg, "which nothing below the flavor company holds") {
		t.Errorf("an override of nothing: %v", err)
	}
}

func TestTheFrontmatterReaderReadsPlainKeysAndRewritesARecord(t *testing.T) {
	text := "---\n# a comment\nname: \"Acme Co\"\nsupports: 4\nparent: '../company'\nwhen: >\n  a folded\n  text\napplies-to:\n  - \"*.go\"\nskills: [a, b]\nrequired: true\n---\n\nbody: not a key\n"
	keys, has := frontmatter(text)
	want := map[string]string{"name": "Acme Co", "supports": "4", "parent": "../company", "required": "true"}
	if !has || !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %q (%v), want %q", keys, has, want)
	}
	for _, none := range []string{"no frontmatter\n", "---\nname: x\n", " ---\nname: x\n---\n"} {
		if _, has := frontmatter(none); has {
			t.Errorf("%q has frontmatter", none)
		}
	}
	out, ok := setFrontmatter(text, map[string]string{"supports": "5", "replaces-sha256": "abc"})
	if !ok || out != strings.Replace(strings.Replace(text, "supports: 4", "supports: 5", 1), "required: true\n---", "required: true\nreplaces-sha256: abc\n---", 1) {
		t.Errorf("the rewritten text is\n%s", out)
	}
}

func TestTheFrontmatterIsReadAsThePackageCheckReadsIt(t *testing.T) {
	// The cases are one file, which tests/frontmatter_parity_test.py reads too, with the reader of
	// scripts/check_package.py. Each reader has to give every plain value of every case, so the two give
	// one value for a key that both read.
	text, err := os.ReadFile(filepath.Join("..", "..", "tests", "fixtures", "frontmatter.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			About string            `json:"about"`
			Text  string            `json:"text"`
			Has   bool              `json:"has"`
			Plain map[string]string `json:"plain"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(text, &fixture); err != nil || len(fixture.Cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	for _, c := range fixture.Cases {
		keys, has := frontmatter(c.Text)
		if has != c.Has {
			t.Errorf("%s: has a frontmatter = %v, want %v", c.About, has, c.Has)
		}
		for key, want := range c.Plain {
			if got, there := keys[key]; !there || got != want {
				t.Errorf("%s: %s = %q (there: %v), want %q", c.About, key, got, there, want)
			}
		}
	}
}

func TestDiffLinesShowsEachChangeWithTheLinesAroundIt(t *testing.T) {
	old := strings.Split("a b c d e f g h i j", " ")
	new := strings.Split("a b X d e f g h i J k", " ")
	want := []string{"  a", "  b", "- c", "+ X", "  d", "  e", "...", "  h", "  i", "- j", "+ J", "+ k"}
	if got := diffLines(old, new); !reflect.DeepEqual(got, want) {
		t.Errorf("diff = %q, want %q", got, want)
	}
	if got := diffLines(old, old); got != nil {
		t.Errorf("the same text gives %q", got)
	}
}
